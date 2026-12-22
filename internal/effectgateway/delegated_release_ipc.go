package effectgateway

// Protected local IPC between the installed KeyCLI Go release host and the
// MockTimer Node private entry. One exact JSON request per Unix stream
// connection, one exact JSON response, no token value ever crosses this
// boundary. The socket path, owner UID and peer UID are pinned by the host.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/camem2442/keycli/internal/hostbridge"
	"golang.org/x/sys/unix"
)

const (
	releaseIPCMaxRequest  = 128 << 10
	releaseIPCMaxResponse = 2 << 20
	releaseIPCReadTimeout = 5 * time.Second
	releaseIPCRequestID   = `^[A-Za-z0-9._:-]{8,128}$`
)

var releaseIPCRequestIDPattern = regexp.MustCompile(releaseIPCRequestID)

var errReleaseIPC = errors.New("release host IPC unavailable")

// DelegatedReleaseIPCOptions pins the protected Unix stream endpoint. UID must
// equal the effective UID of the serving process; the direct parent directory
// must be protected for that UID (or a protected shared ancestor).
type DelegatedReleaseIPCOptions struct {
	Release    *DelegatedRelease
	Path       string
	UID        uint32
	Now        func() time.Time
	RequestTTL time.Duration
}

// DelegatedReleaseIPCServer serves the fixed delegated release host methods on
// one protected Unix stream socket.
type DelegatedReleaseIPCServer struct {
	release    *DelegatedRelease
	path       string
	uid        uint32
	now        func() time.Time
	requestTTL time.Duration

	mu       sync.Mutex
	listener *net.UnixListener
	closed   chan struct{}
	wg       sync.WaitGroup
}

type releaseIPCRequest struct {
	Version int             `json:"v"`
	ID      string          `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
}

type releaseIPCResponse struct {
	Version int    `json:"v"`
	ID      string `json:"id"`
	OK      bool   `json:"ok"`
	Result  any    `json:"result,omitempty"`
	Error   string `json:"error,omitempty"`
}

type releaseIPCError struct {
	code string
}

func (e releaseIPCError) Error() string { return e.code }

// NewDelegatedReleaseIPCServer validates the exact socket location and UID. It
// does not create the socket until Serve is called. An existing path is never
// removed or replaced.
func NewDelegatedReleaseIPCServer(opts DelegatedReleaseIPCOptions) (*DelegatedReleaseIPCServer, error) {
	if opts.Release == nil || opts.Release.WorkerReleaseHost == nil || opts.Release.read == nil ||
		opts.Path == "" || len(opts.Path) > 103 || !filepath.IsAbs(opts.Path) ||
		filepath.Clean(opts.Path) != opts.Path || opts.Path == "/" {
		return nil, errReleaseIPC
	}
	uid := uint32(os.Geteuid())
	if opts.UID != uid {
		return nil, errReleaseIPC
	}
	dir, name, err := openAuthorityParent(opts.Path, uid, uid)
	if err != nil || name == "" {
		return nil, errReleaseIPC
	}
	defer dir.Close()
	var st unix.Stat_t
	if err := unix.Fstatat(int(dir.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW); !errors.Is(err, os.ErrNotExist) {
		return nil, errReleaseIPC
	}
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	ttl := opts.RequestTTL
	if ttl <= 0 || ttl > 15*time.Minute {
		ttl = 2 * time.Minute
	}
	return &DelegatedReleaseIPCServer{release: opts.Release, path: opts.Path, uid: uid,
		now: now, requestTTL: ttl, closed: make(chan struct{})}, nil
}

// Serve creates the pinned socket and accepts requests until ctx is cancelled
// or Close is called. On return the socket file is removed only if it is still
// the same socket this server created.
func (s *DelegatedReleaseIPCServer) Serve(ctx context.Context) error {
	if s == nil || ctx == nil {
		return errReleaseIPC
	}
	dir, name, err := openAuthorityParent(s.path, s.uid, s.uid)
	if err != nil {
		return errReleaseIPC
	}
	var existing unix.Stat_t
	if err := unix.Fstatat(int(dir.Fd()), name, &existing, unix.AT_SYMLINK_NOFOLLOW); !errors.Is(err, os.ErrNotExist) {
		_ = dir.Close()
		return errReleaseIPC
	}
	_ = dir.Close()
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: s.path, Net: "unix"})
	if err != nil {
		return errReleaseIPC
	}
	// The server owns removal explicitly so a replacement at the same path is
	// never unlinked by the listener or by our cleanup.
	listener.SetUnlinkOnClose(false)
	createdInfo, err := os.Lstat(s.path)
	createdStat, createdOK := createdInfoSys(createdInfo)
	if err != nil || !createdOK || createdInfo.Mode()&os.ModeSocket == 0 ||
		createdInfo.Mode()&os.ModeSymlink != 0 || createdStat.Uid != s.uid {
		_ = listener.Close()
		return errReleaseIPC
	}
	removeCreated := func() {
		info, err := os.Lstat(s.path)
		stat, ok := createdInfoSys(info)
		if err != nil || !ok || info.Mode()&os.ModeSocket == 0 ||
			info.Mode()&os.ModeSymlink != 0 || stat.Uid != s.uid ||
			stat.Dev != createdStat.Dev || stat.Ino != createdStat.Ino {
			return
		}
		_ = os.Remove(s.path)
	}
	if err := os.Chmod(s.path, 0o600); err != nil {
		_ = listener.Close()
		removeCreated()
		return errReleaseIPC
	}
	info, err := os.Lstat(s.path)
	stat, statOK := createdInfoSys(info)
	if err != nil || !statOK || info.Mode() != os.ModeSocket|0600 || !socketOwnedBy(info, s.uid) ||
		stat.Dev != createdStat.Dev || stat.Ino != createdStat.Ino {
		_ = listener.Close()
		removeCreated()
		return errReleaseIPC
	}
	s.mu.Lock()
	s.listener = listener
	s.mu.Unlock()
	defer func() {
		_ = listener.Close()
		removeCreated()
	}()
	go func() {
		select {
		case <-ctx.Done():
			_ = listener.Close()
		case <-s.closed:
			_ = listener.Close()
		}
	}()
	for {
		conn, err := listener.AcceptUnix()
		if err != nil {
			select {
			case <-ctx.Done():
				s.wg.Wait()
				return nil
			case <-s.closed:
				s.wg.Wait()
				return nil
			default:
			}
			if errors.Is(err, net.ErrClosed) {
				s.wg.Wait()
				return nil
			}
			continue
		}
		s.wg.Add(1)
		go func(conn *net.UnixConn) {
			defer s.wg.Done()
			s.handle(conn)
		}(conn)
	}
}

// Close stops a running Serve. It is safe to call more than once.
func (s *DelegatedReleaseIPCServer) Close() {
	if s == nil {
		return
	}
	select {
	case <-s.closed:
	default:
		close(s.closed)
	}
	s.mu.Lock()
	if s.listener != nil {
		_ = s.listener.Close()
	}
	s.mu.Unlock()
}

func (s *DelegatedReleaseIPCServer) handle(conn *net.UnixConn) {
	defer conn.Close()
	if !hostbridge.UnixPeerUID(conn, s.uid) {
		return
	}
	if err := conn.SetReadDeadline(time.Now().Add(releaseIPCReadTimeout)); err != nil {
		return
	}
	raw, err := readBoundedFrame(conn, releaseIPCMaxRequest)
	if err != nil {
		return
	}
	req, err := decodeReleaseIPCRequest(raw)
	if err != nil {
		s.writeResponse(conn, releaseIPCResponse{Version: 1, ID: "", OK: false, Error: "REQUEST_INVALID"})
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), s.requestTTL)
	defer cancel()
	result, code := s.dispatch(ctx, req.Method, req.Params)
	response := releaseIPCResponse{Version: 1, ID: req.ID, OK: code == ""}
	if code == "" {
		response.Result = result
	} else {
		response.Error = code
	}
	s.writeResponse(conn, response)
}

func (s *DelegatedReleaseIPCServer) writeResponse(conn *net.UnixConn, response releaseIPCResponse) {
	raw, err := json.Marshal(response)
	if err != nil || len(raw) > releaseIPCMaxResponse {
		return
	}
	_ = conn.SetWriteDeadline(time.Now().Add(releaseIPCReadTimeout))
	_, _ = conn.Write(raw)
	_ = conn.CloseWrite()
}

func readBoundedFrame(conn net.Conn, max int) ([]byte, error) {
	var out []byte
	buffer := make([]byte, 32<<10)
	for {
		n, err := conn.Read(buffer)
		if n > 0 {
			if len(out)+n > max {
				return nil, errReleaseIPC
			}
			out = append(out, buffer[:n]...)
		}
		if err == io.EOF {
			if len(out) == 0 {
				return nil, errReleaseIPC
			}
			return out, nil
		}
		if err != nil {
			return nil, errReleaseIPC
		}
	}
}

func decodeReleaseIPCRequest(raw []byte) (releaseIPCRequest, error) {
	var req releaseIPCRequest
	if err := decodeStrictObject(raw, &req, false); err != nil || req.Version != 1 ||
		!releaseIPCRequestIDPattern.MatchString(req.ID) || req.Method == "" ||
		len(req.Params) == 0 || !utf8.Valid(req.Params) {
		return releaseIPCRequest{}, errReleaseIPC
	}
	// Parameter objects are revalidated per method; only reconcileVersionEffect
	// accepts an explicit null observationSha256 from the Node caller.
	if _, err := strictObjectFields(req.Params, true); err != nil {
		return releaseIPCRequest{}, errReleaseIPC
	}
	return req, nil
}

func (s *DelegatedReleaseIPCServer) dispatch(ctx context.Context, method string, params json.RawMessage) (any, string) {
	if s == nil || s.release == nil || ctx.Err() != nil {
		return nil, "RELEASE_HOST_UNAVAILABLE"
	}
	var (
		result any
		err    error
	)
	if !releaseIPCMethodAllowed(method) {
		return nil, "METHOD_UNKNOWN"
	}
	if method == "reconcileVersionEffect" {
		if strictObjectNoNullsExcept(params, map[string]bool{"observationSha256": true}) != nil {
			return nil, "REQUEST_INVALID"
		}
	} else if strictObjectNoNullsExcept(params, nil) != nil {
		return nil, "REQUEST_INVALID"
	}
	switch method {
	case "inspectCredentialOwner":
		var p struct {
			SubjectSHA256 string                      `json:"subjectSha256"`
			Plan          WorkerReleaseCredentialPlan `json:"plan"`
		}
		if decodeStrictObject(params, &p, false) != nil || p.SubjectSHA256 == "" || p.Plan.Mode == "" {
			return nil, "REQUEST_INVALID"
		}
		result, err = s.release.InspectCredentialOwner(ctx, p.SubjectSHA256, p.Plan)
	case "issueReleaseCredential":
		var p ReleaseCredentialRequest
		if decodeStrictObject(params, &p, false) != nil || p.ExpiresAt <= 0 {
			return nil, "REQUEST_INVALID"
		}
		result, err = s.release.IssueReleaseCredential(ctx, p)
	case "revokeReleaseCredential":
		var p ReleaseCredentialRequest
		if decodeStrictObject(params, &p, false) != nil || p.ExpiresAt <= 0 {
			return nil, "REQUEST_INVALID"
		}
		result, err = s.release.RevokeReleaseCredential(ctx, p)
	case "checkVersionAuthority":
		var p ReleaseEffectBinding
		if decodeStrictObject(params, &p, false) != nil || p.Operation == "" {
			return nil, "REQUEST_INVALID"
		}
		result, err = s.release.CheckVersionAuthority(ctx, p)
	case "consumeReservedVersionEffect":
		var p releaseConsumeIPCParams
		if decodeStrictObject(params, &p, false) != nil || p.JournalID == "" || p.Operation == "" ||
			p.ResourceFenceCurrent != true || p.JournalState != "RESERVED" {
			return nil, "REQUEST_INVALID"
		}
		result, err = s.release.ConsumeReservedVersionEffect(ctx, p.reservation())
	case "reconcileVersionEffect":
		var p releaseReconcileIPCParams
		if decodeStrictObject(params, &p, true) != nil || p.Operation == "" || p.Outcome == "" {
			return nil, "REQUEST_INVALID"
		}
		if p.ObservationSHA256 != nil && !journalDigestValid(*p.ObservationSHA256) {
			return nil, "REQUEST_INVALID"
		}
		if p.ResourceFenceCurrent != true || p.JournalState != "RESERVED" {
			return nil, "REQUEST_INVALID"
		}
		result, err = s.release.ReconcileVersionEffect(ctx, p.reservation(), p.Outcome)
	case "recoverVersionEffect":
		var p ReleaseEffectBinding
		if decodeStrictObject(params, &p, false) != nil || p.Operation == "" || p.VersionID != "" {
			return nil, "REQUEST_INVALID"
		}
		result, err = s.release.RecoverVersionEffect(ctx, p)
	case "observeWorkerVersions":
		var p ReleaseUploadLookup
		if decodeStrictObject(params, &p, false) != nil || p.SubjectSHA256 == "" {
			return nil, "REQUEST_INVALID"
		}
		result, err = s.release.ObserveWorkerVersions(ctx, p)
	case "observeDeployment":
		var p DeploymentObservationPurpose
		if decodeStrictObject(params, &p, false) != nil || p.Operation == "" {
			return nil, "REQUEST_INVALID"
		}
		result, err = s.release.ObserveDeploymentFor(ctx, p)
	default:
		return nil, "METHOD_UNKNOWN"
	}
	if err != nil {
		return nil, "RELEASE_HOST_UNAVAILABLE"
	}
	return result, ""
}

type releaseConsumeIPCParams struct {
	SubjectSHA256        string    `json:"subjectSha256"`
	Head                 string    `json:"head"`
	Holder               string    `json:"holder"`
	Operation            string    `json:"operation"`
	PlanDigest           string    `json:"planDigest"`
	MutationID           string    `json:"mutationId"`
	ResourceDigest       string    `json:"resourceDigest"`
	TargetDigest         string    `json:"targetDigest"`
	VersionID            string    `json:"versionId,omitempty"`
	JournalID            string    `json:"journalId"`
	ExpiresAt            int64     `json:"expiresAt"`
	ObservedAt           time.Time `json:"observedAt"`
	ResourceFenceCurrent bool      `json:"resourceFenceCurrent"`
	JournalState         string    `json:"journalState"`
}

func (p releaseConsumeIPCParams) reservation() ReleaseReservation {
	return ReleaseReservation{
		ReleaseEffectBinding: ReleaseEffectBinding{
			SubjectSHA256: p.SubjectSHA256, Head: p.Head, Holder: p.Holder,
			Operation: p.Operation, PlanDigest: p.PlanDigest, MutationID: p.MutationID,
			ResourceDigest: p.ResourceDigest, TargetDigest: p.TargetDigest, VersionID: p.VersionID,
		},
		JournalID: p.JournalID, ObservedAt: p.ObservedAt, ExpiresAt: p.ExpiresAt,
	}
}

type releaseReconcileIPCParams struct {
	SubjectSHA256        string    `json:"subjectSha256"`
	Head                 string    `json:"head"`
	Holder               string    `json:"holder"`
	Operation            string    `json:"operation"`
	PlanDigest           string    `json:"planDigest"`
	MutationID           string    `json:"mutationId"`
	ResourceDigest       string    `json:"resourceDigest"`
	TargetDigest         string    `json:"targetDigest"`
	VersionID            string    `json:"versionId,omitempty"`
	JournalID            string    `json:"journalId"`
	ExpiresAt            int64     `json:"expiresAt"`
	ObservedAt           time.Time `json:"observedAt"`
	ResourceFenceCurrent bool      `json:"resourceFenceCurrent"`
	JournalState         string    `json:"journalState"`
	Outcome              string    `json:"outcome"`
	ObservationSHA256    *string   `json:"observationSha256"`
}

func (p releaseReconcileIPCParams) reservation() ReleaseReservation {
	return ReleaseReservation{
		ReleaseEffectBinding: ReleaseEffectBinding{
			SubjectSHA256: p.SubjectSHA256, Head: p.Head, Holder: p.Holder,
			Operation: p.Operation, PlanDigest: p.PlanDigest, MutationID: p.MutationID,
			ResourceDigest: p.ResourceDigest, TargetDigest: p.TargetDigest, VersionID: p.VersionID,
		},
		JournalID: p.JournalID, ObservedAt: p.ObservedAt, ExpiresAt: p.ExpiresAt,
	}
}

func journalDigestValid(value string) bool {
	if len(value) != 64 {
		return false
	}
	for _, r := range value {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}

func socketOwnedBy(info os.FileInfo, uid uint32) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uid
}

func releaseIPCMethodAllowed(method string) bool {
	switch method {
	case "inspectCredentialOwner", "issueReleaseCredential", "revokeReleaseCredential",
		"checkVersionAuthority", "consumeReservedVersionEffect", "reconcileVersionEffect",
		"recoverVersionEffect", "observeWorkerVersions", "observeDeployment":
		return true
	default:
		return false
	}
}

func createdInfoSys(info os.FileInfo) (*syscall.Stat_t, bool) {
	if info == nil {
		return nil, false
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	return stat, ok && stat != nil
}
