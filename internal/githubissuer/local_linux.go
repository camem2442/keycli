//go:build linux

package githubissuer

import (
	"bytes"
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

const reuseRequest = "reuse-v3 "
const boundRequest = "bound-v3 "
const boundReuseRequest = "reuse-bound-v3 "

type serviceConfig struct {
	AppID          int64  `json:"app_id"`
	InstallationID int64  `json:"installation_id"`
	Socket         string `json:"socket"`
	SocketGID      uint32 `json:"socket_gid"`
	CallerUID      uint32 `json:"caller_uid"`
	PrivateKey     string `json:"private_key_file"`
	StateDir       string `json:"state_dir"`
	Scope          Scope  `json:"scope"`
}

type wireLease struct {
	Lease
	Status string `json:"status"`
}

// Serve runs in an independently provisioned Linux user. It performs no
// privilege elevation, service registration or network bind.
func Serve(ctx context.Context, configPath string) error {
	cfg, key, err := loadService(configPath)
	if err != nil {
		return err
	}
	lock, err := lockState(cfg.StateDir)
	if err != nil {
		return err
	}
	defer lock.Close()
	serviceCtx, stop := context.WithCancel(ctx)
	registration := registrationActive(cfg, func() (serviceConfig, error) { return readServiceConfig(configPath) })
	broker := &Broker{api: newGitHubProvider(cfg.AppID, cfg.InstallationID, key, cfg.Scope),
		journal: fileJournal{dir: cfg.StateDir}, now: time.Now,
		active: func() bool { return serviceCtx.Err() == nil && registration() }}
	err = serveSocket(serviceCtx, cfg, broker)
	stop()
	// Hold the journal lock until the last issuance has settled.
	broker.drain()
	return err
}

func registrationActive(cfg serviceConfig, load func() (serviceConfig, error)) func() bool {
	var revoked atomic.Bool
	return func() bool {
		if revoked.Load() {
			return false
		}
		current, err := load()
		if err != nil || current != cfg {
			revoked.Store(true)
		}
		return !revoked.Load()
	}
}

func readServiceConfig(configPath string) (serviceConfig, error) {
	uid := uint32(os.Geteuid())
	var cfg serviceConfig
	if uid == 0 {
		return cfg, ErrRejected
	}
	config, err := readOwnerFile(configPath, uid)
	if err != nil {
		return cfg, err
	}
	decoder := json.NewDecoder(bytes.NewReader(config))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&cfg); err != nil || decoder.Decode(new(any)) != io.EOF ||
		cfg.AppID <= 0 || cfg.InstallationID <= 0 || cfg.CallerUID == 0 || cfg.CallerUID == uid || cfg.SocketGID == 0 || !cfg.Scope.Valid() {
		return cfg, ErrRejected
	}
	if !cleanPath(cfg.Socket) || checkDirectory(filepath.Dir(cfg.Socket), uid, false) != nil ||
		checkDirectory(cfg.StateDir, uid, true) != nil {
		return cfg, ErrRejected
	}

	return cfg, nil
}

func loadService(configPath string) (serviceConfig, *rsa.PrivateKey, error) {
	cfg, err := readServiceConfig(configPath)
	if err != nil {
		return cfg, nil, err
	}
	uid := uint32(os.Geteuid())
	keyBytes, err := readOwnerFile(cfg.PrivateKey, uid)
	if err != nil {
		return cfg, nil, err
	}
	key, err := parsePrivateKey(keyBytes)
	clear(keyBytes)
	if err != nil {
		return cfg, nil, err
	}
	return cfg, key, nil
}

func serveSocket(ctx context.Context, cfg serviceConfig, b *Broker) error {
	path := cfg.Socket
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return ErrUnavailable
	}
	defer listener.Close()
	if os.Chown(path, -1, int(cfg.SocketGID)) != nil || os.Chmod(path, 0660) != nil {
		return ErrRejected
	}
	stop := context.AfterFunc(ctx, func() { _ = listener.Close() })
	defer stop()
	slots := make(chan struct{}, 16)
	var clients sync.WaitGroup
	defer clients.Wait()
	for {
		conn, err := listener.AcceptUnix()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return ErrUnavailable
		}
		if !peerUID(conn, cfg.CallerUID) {
			conn.Close()
			continue
		}
		select {
		case slots <- struct{}{}:
			clients.Add(1)
			go func() {
				defer clients.Done()
				defer func() { <-slots }()
				serveClient(ctx, conn, b, cfg)
			}()
		default:
			conn.Close()
		}
	}
}

func serveClient(ctx context.Context, conn *net.UnixConn, b *Broker, cfg serviceConfig) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(32 * time.Second))
	raw, err := io.ReadAll(io.LimitReader(conn, 512))
	if err != nil {
		return
	}
	request, ok := strings.CutSuffix(string(raw), "\n")
	if !ok {
		return
	}
	expected, err := parseLeaseRequest(request, cfg)
	var lease Lease
	if err == nil && !b.registrationAvailable() {
		err = ErrRejected
	}
	if err == nil {
		lease, err = b.acquireMatching(ctx, expected)
		if err == nil && !b.registrationAvailable() {
			lease, err = Lease{}, ErrRejected
		}
	}
	status := "ok"
	switch {
	case errors.Is(err, ErrHold):
		status = "hold"
	case errors.Is(err, ErrClock):
		status = "clock_unverified"
	case errors.Is(err, ErrRejected):
		status = "rejected"
	case err != nil:
		status = "unavailable"
	}
	_ = json.NewEncoder(conn).Encode(wireLease{Lease: lease, Status: status})
}

func parseLeaseRequest(request string, cfg serviceConfig) (string, error) {
	if request == exactLeaseRequest(cfg.AppID, cfg.InstallationID, cfg.Scope) {
		return "", nil
	}
	for _, prefix := range []string{
		reuseRequest + cfg.Scope.Repository + " ",
		boundReuseRequest + bindingRequestSuffix(cfg.AppID, cfg.InstallationID, cfg.Scope) + " ",
	} {
		if id, ok := strings.CutPrefix(request, prefix); ok && validLeaseID(id) {
			return id, nil
		}
	}
	return "", ErrRejected
}

func exactLeaseRequest(app, installation int64, scope Scope) string {
	return boundRequest + bindingRequestSuffix(app, installation, scope)
}

func bindingRequestSuffix(app, installation int64, scope Scope) string {
	return strconv.FormatInt(app, 10) + " " + strconv.FormatInt(installation, 10) +
		" " + strconv.FormatInt(scope.AccountID, 10) + " " + strconv.FormatInt(scope.RepositoryID, 10) +
		" " + scope.Repository
}

// AcquireFor checks the complete expected binding before the broker may mint.
func AcquireFor(ctx context.Context, path string, uid uint32, app, installation int64, scope Scope) (Lease, error) {
	if app <= 0 || installation <= 0 || !scope.Valid() {
		return Lease{}, ErrRejected
	}
	return acquire(ctx, path, uid, exactLeaseRequest(app, installation, scope))
}

// Reacquire only revalidates a previously observed lease. It never issues a substitute.
func Reacquire(ctx context.Context, path string, uid uint32, repository, id string) (Lease, error) {
	if !validLeaseID(id) || !ValidRepository(repository) {
		return Lease{}, ErrRejected
	}
	return acquire(ctx, path, uid, reuseRequest+repository+" "+id)
}

// ReacquireFor revalidates the exact bound lease without permitting a new issuance.
func ReacquireFor(ctx context.Context, path string, uid uint32, app, installation int64, scope Scope, id string) (Lease, error) {
	if app <= 0 || installation <= 0 || !scope.Valid() || !validLeaseID(id) {
		return Lease{}, ErrRejected
	}
	return acquire(ctx, path, uid, boundReuseRequest+bindingRequestSuffix(app, installation, scope)+" "+id)
}

func acquire(ctx context.Context, path string, uid uint32, request string) (Lease, error) {
	if !cleanPath(path) || uid == 0 || uid == uint32(os.Geteuid()) ||
		checkDirectory(filepath.Dir(path), uid, false) != nil {
		return Lease{}, ErrRejected
	}
	info, err := os.Lstat(path)
	if err != nil {
		return Lease{}, ErrUnavailable
	}
	if info.Mode()&os.ModeSocket == 0 || info.Mode().Perm() != 0660 || !owned(info, uid) {
		return Lease{}, ErrRejected
	}
	c, err := (&net.Dialer{Timeout: 2 * time.Second}).DialContext(ctx, "unix", path)
	if err != nil {
		return Lease{}, ErrUnavailable
	}
	conn := c.(*net.UnixConn)
	defer conn.Close()
	if !peerUID(conn, uid) {
		return Lease{}, ErrRejected
	}
	stop := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer stop()
	_ = conn.SetDeadline(time.Now().Add(32 * time.Second))
	if _, err := io.WriteString(conn, request+"\n"); err != nil || conn.CloseWrite() != nil {
		return Lease{}, ErrUnavailable
	}
	var wire wireLease
	if err := readJSON(conn, 16*1024, &wire); err != nil {
		return Lease{}, err
	}
	switch wire.Status {
	case "hold":
		return Lease{}, ErrHold
	case "clock_unverified":
		return Lease{}, ErrClock
	case "rejected":
		return Lease{}, ErrRejected
	case "ok":
		if validToken(wire.Token) && validLeaseID(wire.ID) && wire.AppID > 0 && wire.InstallationID > 0 && wire.Scope.Valid() &&
			wire.Expires.After(time.Now().Add(time.Minute)) &&
			wire.Expires.Before(time.Now().Add(62*time.Minute)) {
			return wire.Lease, nil
		}
	}
	return Lease{}, ErrUnavailable
}

func peerUID(conn *net.UnixConn, uid uint32) bool {
	raw, err := conn.SyscallConn()
	if err != nil {
		return false
	}
	match := false
	err = raw.Control(func(fd uintptr) {
		peer, err := unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
		match = err == nil && peer.Uid == uid
	})
	return err == nil && match
}

func cleanPath(path string) bool {
	return filepath.IsAbs(path) && filepath.Clean(path) == path && path != "/"
}

func owned(info os.FileInfo, uid uint32) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && stat.Uid == uid
}

// Parent paths must not be redirectable by the caller. A root-owned sticky
// ancestor is safe beneath an owned child directory with the checked name.
func checkDirectory(path string, uid uint32, private bool) error {
	if !cleanPath(path) {
		return ErrRejected
	}
	info, err := os.Lstat(path)
	if err != nil || !info.IsDir() || !owned(info, uid) ||
		info.Mode().Perm()&0022 != 0 || (private && info.Mode().Perm() != 0700) {
		return ErrRejected
	}
	for path = filepath.Dir(path); path != "/"; path = filepath.Dir(path) {
		info, err = os.Lstat(path)
		if err != nil || !info.IsDir() || (!owned(info, 0) && !owned(info, uid)) {
			return ErrRejected
		}
		if info.Mode().Perm()&0022 != 0 && !(owned(info, 0) && info.Mode()&os.ModeSticky != 0) {
			return ErrRejected
		}
	}
	return nil
}

func readOwnerFile(path string, uid uint32) ([]byte, error) {
	if !cleanPath(path) || checkDirectory(filepath.Dir(path), uid, true) != nil {
		return nil, ErrRejected
	}
	fd, err := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, ErrRejected
	}
	f := os.NewFile(uintptr(fd), path)
	defer f.Close()
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() || !owned(info, uid) || info.Mode().Perm() != 0600 ||
		info.Sys().(*syscall.Stat_t).Nlink != 1 {
		return nil, ErrRejected
	}
	raw, err := io.ReadAll(io.LimitReader(f, 64*1024+1))
	if err != nil || len(raw) > 64*1024 {
		return nil, ErrRejected
	}
	return raw, nil
}

func parsePrivateKey(raw []byte) (*rsa.PrivateKey, error) {
	block, rest := pem.Decode(raw)
	if block == nil || len(bytes.TrimSpace(rest)) != 0 {
		return nil, ErrRejected
	}
	key, err := x509.ParsePKCS1PrivateKey(block.Bytes)
	if err != nil {
		parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
		var ok bool
		key, ok = parsed.(*rsa.PrivateKey)
		if err != nil || !ok {
			return nil, ErrRejected
		}
	}
	if key.N.BitLen() < 2048 || key.Validate() != nil {
		return nil, ErrRejected
	}
	return key, nil
}

func lockState(dir string) (*os.File, error) {
	fd, err := unix.Open(filepath.Join(dir, "owner.lock"), unix.O_CREAT|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, ErrHold
	}
	file := os.NewFile(uintptr(fd), "owner.lock")
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || !owned(info, uint32(os.Geteuid())) ||
		info.Mode().Perm() != 0600 || info.Sys().(*syscall.Stat_t).Nlink != 1 ||
		unix.Flock(fd, unix.LOCK_EX|unix.LOCK_NB) != nil {
		file.Close()
		return nil, ErrHold
	}
	return file, nil
}

type fileJournal struct{ dir string }

func (j fileJournal) path() string { return filepath.Join(j.dir, "issuance-pending") }

func (j fileJournal) check() error {
	if _, err := os.Lstat(j.path()); !errors.Is(err, os.ErrNotExist) {
		return ErrHold
	}
	return nil
}

func (j fileJournal) begin() error {
	f, err := os.OpenFile(j.path(), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return ErrHold
	}
	if f.Close() != nil {
		return ErrHold
	}
	return j.sync()
}

func (j fileJournal) complete() error {
	if err := os.Remove(j.path()); err != nil {
		return ErrHold
	}
	return j.sync()
}

func (j fileJournal) sync() error {
	dir, err := os.Open(j.dir)
	if err != nil {
		return ErrHold
	}
	defer dir.Close()
	if dir.Sync() != nil {
		return ErrHold
	}
	return nil
}

// BootDigest reports the current Linux boot without assuming the host role.
func BootDigest() (string, error) {
	raw, err := os.ReadFile("/proc/sys/kernel/random/boot_id")
	id := strings.TrimSpace(string(raw))
	if err != nil || len(id) != 36 {
		return "", ErrUnavailable
	}
	digest := sha256.Sum256([]byte(id))
	return hex.EncodeToString(digest[:]), nil
}

func Preflight(configPath string) (PreflightResult, error) {
	cfg, _, err := loadService(configPath)
	if err != nil {
		return PreflightResult{}, err
	}
	return preflight(cfg)
}

// CheckRegistration compares the preflight result before making App-JWT reads.
func CheckRegistration(ctx context.Context, configPath string, matches func(PreflightResult) bool) (PreflightResult, error) {
	cfg, key, err := loadService(configPath)
	if err != nil {
		return PreflightResult{}, err
	}
	result, err := preflight(cfg)
	if err != nil {
		return PreflightResult{}, err
	}
	if !matches(result) {
		return PreflightResult{}, ErrRejected
	}
	if _, err := newGitHubProvider(cfg.AppID, cfg.InstallationID, key, cfg.Scope).prepare(ctx); err != nil {
		return PreflightResult{}, err
	}
	result.Status = "registration_membership_verified"
	return result, nil
}

func preflight(cfg serviceConfig) (PreflightResult, error) {
	if _, err := os.Lstat(cfg.Socket); !errors.Is(err, os.ErrNotExist) {
		return PreflightResult{}, ErrUnavailable
	}
	groups, err := os.Getgroups()
	if err != nil {
		return PreflightResult{}, ErrRejected
	}
	groupPresent := uint32(os.Getegid()) == cfg.SocketGID
	for _, group := range groups {
		groupPresent = groupPresent || uint32(group) == cfg.SocketGID
	}
	if !groupPresent {
		return PreflightResult{}, ErrRejected
	}
	if err := (fileJournal{dir: cfg.StateDir}).check(); err != nil {
		return PreflightResult{}, err
	}
	boot, err := BootDigest()
	if err != nil {
		return PreflightResult{}, err
	}
	return PreflightResult{Status: "local_config_verified", AppID: cfg.AppID,
		InstallationID: cfg.InstallationID, CallerUID: cfg.CallerUID, IssuerUID: uint32(os.Geteuid()),
		BootSHA256: boot, Scope: cfg.Scope, Socket: cfg.Socket}, nil
}
