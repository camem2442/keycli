package file

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"filippo.io/age"
	"github.com/camem2442/keycli/internal/backend"
	"github.com/camem2442/keycli/internal/config"
	"github.com/camem2442/keycli/internal/kcerrors"
)

func init() {
	backend.Register("file", func(ctx context.Context, instanceName string, spec any) (backend.Backend, error) {
		args, ok := spec.(backend.BackendBuildArgs)
		if !ok {
			return nil, fmt.Errorf("file: invalid build args")
		}
		path := args.Spec.Path
		if path == "" {
			path = filepath.Join(args.Deps.Home, ".kc", "store.age")
		}
		return &Store{
			instance: instanceName,
			path:     path,
			home:     args.Deps.Home,
			cfg:      args.Deps.Config,
			security: args.Deps.SecurityRunner,
		}, nil
	})
}

type secretRecord struct {
	// Value is the legacy plain-text spelling written by older builds. It is
	// read for compatibility and never written again.
	Value string `json:"value,omitempty"`
	// ValueB64 is the raw secret bytes in standard Base64. JSON strings cannot
	// carry arbitrary bytes: invalid UTF-8 is replaced with U+FFFD on encode,
	// which corrupts keys and encrypted blobs. Every new value uses this field
	// so the store contract is "opaque bytes", not "text".
	ValueB64 string     `json:"value_b64,omitempty"`
	Note     string     `json:"note,omitempty"`
	Expires  *time.Time `json:"expires,omitempty"`
	Kind     string     `json:"kind,omitempty"`
	URL      string     `json:"url,omitempty"`
	Username string     `json:"username,omitempty"`
}

// decodeValue returns the stored bytes. A legacy text record decodes as its
// raw UTF-8 bytes; a new record decodes Base64. A malformed Base64 payload is
// an error rather than a silent empty value.
func (r secretRecord) decodeValue() ([]byte, error) {
	if r.ValueB64 == "" {
		return []byte(r.Value), nil
	}
	value, err := base64.StdEncoding.DecodeString(r.ValueB64)
	if err != nil {
		return nil, fmt.Errorf("file store: secret value is not valid base64: %w", err)
	}
	return value, nil
}

type storeData struct {
	Secrets       map[string]secretRecord `json:"secrets"`
	LedgerHMACKey string                  `json:"ledger_hmac_key,omitempty"`
}

// Store is an age-encrypted file backend.
const ageKeyService = "kc.age"
const ageKeyAccount = "kc"

type Store struct {
	instance string
	path     string
	home     string
	cfg      config.Config
	security backend.SecurityRunner
	mu       sync.Mutex
}

func (s *Store) InstanceName() string { return s.instance }
func (s *Store) Kind() string         { return "file" }
func (s *Store) Caps() backend.Capabilities {
	return backend.Capabilities{CanWrite: true, CanList: true, HasMetadata: true}
}

func (s *Store) Available(ctx context.Context) (bool, string, error) {
	if _, err := s.loadIdentity(); err != nil {
		if errors.Is(err, kcerrors.ErrLocked) {
			if _, statErr := os.Stat(s.path); statErr == nil {
				return false, "", fmt.Errorf("%w", kcerrors.ErrLocked)
			}
			return false, "KC_KEY 없음", nil
		}
		return false, err.Error(), nil
	}
	return true, "", nil
}

func (s *Store) Get(ctx context.Context, name string) ([]byte, error) {
	data, err := s.readStore()
	if err != nil {
		return nil, err
	}
	rec, ok := data.Secrets[strings.ToLower(name)]
	if !ok {
		rec, ok = data.Secrets[name]
	}
	if !ok {
		return nil, fmt.Errorf("%w", kcerrors.ErrNotFound)
	}
	return rec.decodeValue()
}

func (s *Store) List(ctx context.Context) ([]backend.Item, error) {
	data, err := s.readStore()
	if err != nil {
		if errors.Is(err, kcerrors.ErrNotFound) {
			return nil, nil
		}
		return nil, err
	}
	var items []backend.Item
	for name, rec := range data.Secrets {
		items = append(items, backend.Item{
			Name:     name,
			Note:     rec.Note,
			Expires:  rec.Expires,
			Kind:     rec.Kind,
			URL:      rec.URL,
			Username: rec.Username,
		})
	}
	return items, nil
}

func (s *Store) Set(ctx context.Context, name string, value []byte, meta backend.Meta) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lockExclusive()
	if err != nil {
		return err
	}
	defer unlock()
	data, err := s.readStoreLocked()
	if err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, kcerrors.ErrNotFound) {
		return err
	}
	if data.Secrets == nil {
		data.Secrets = map[string]secretRecord{}
	}
	key := strings.ToLower(name)
	data.Secrets[key] = secretRecord{
		ValueB64: base64.StdEncoding.EncodeToString(value),
		Note:     meta.Note,
		Expires:  meta.Expires,
		Kind:     meta.Kind,
		URL:      meta.URL,
		Username: meta.Username,
	}
	return s.writeStoreLocked(data)
}

// SetIfAbsent writes only when the canonical name is absent. The check and
// write share the same cross-process lock to avoid overwriting a concurrent set.
func (s *Store) SetIfAbsent(ctx context.Context, name string, value []byte, meta backend.Meta) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lockExclusive()
	if err != nil {
		return err
	}
	defer unlock()
	data, err := s.readStoreLocked()
	if err != nil && !errors.Is(err, os.ErrNotExist) && !errors.Is(err, kcerrors.ErrNotFound) {
		return err
	}
	if data.Secrets == nil {
		data.Secrets = map[string]secretRecord{}
	}
	key := strings.ToLower(name)
	if key == "" {
		return fmt.Errorf("empty secret name")
	}
	for existing := range data.Secrets {
		if strings.EqualFold(existing, key) {
			return fmt.Errorf("secret already exists")
		}
	}
	data.Secrets[key] = secretRecord{
		ValueB64: base64.StdEncoding.EncodeToString(value),
		Note:     meta.Note,
		Expires:  meta.Expires,
		Kind:     meta.Kind,
		URL:      meta.URL,
		Username: meta.Username,
	}
	return s.writeStoreLocked(data)
}

func (s *Store) Delete(ctx context.Context, name string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	unlock, err := s.lockExclusive()
	if err != nil {
		return err
	}
	defer unlock()
	data, err := s.readStoreLocked()
	if err != nil {
		return err
	}
	key := strings.ToLower(name)
	if _, ok := data.Secrets[key]; !ok {
		return fmt.Errorf("%w", kcerrors.ErrNotFound)
	}
	delete(data.Secrets, key)
	return s.writeStoreLocked(data)
}

// lockExclusive serializes read-modify-write operations across processes.
// The lock uses a dedicated sidecar file because the store itself is replaced
// by rename on every write.
func (s *Store) lockExclusive() (func(), error) {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(s.path+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		_ = f.Close()
		return nil, err
	}
	return func() {
		_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		_ = f.Close()
	}, nil
}

func (s *Store) readStore() (storeData, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readStoreLocked()
}

func (s *Store) readStoreLocked() (storeData, error) {
	f, err := os.Open(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return storeData{Secrets: map[string]secretRecord{}}, nil
		}
		return storeData{}, err
	}
	defer f.Close()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_SH); err != nil {
		return storeData{}, err
	}
	defer syscall.Flock(int(f.Fd()), syscall.LOCK_UN)

	id, err := s.loadIdentity()
	if err != nil {
		return storeData{}, err
	}
	r, err := age.Decrypt(f, id)
	if err != nil {
		return storeData{}, fmt.Errorf("%w: decrypt store", kcerrors.ErrLocked)
	}
	raw, err := io.ReadAll(r)
	if err != nil {
		return storeData{}, err
	}
	var data storeData
	if len(raw) == 0 {
		return storeData{Secrets: map[string]secretRecord{}}, nil
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		return storeData{}, err
	}
	if data.Secrets == nil {
		data.Secrets = map[string]secretRecord{}
	}
	return data, nil
}

func (s *Store) writeStoreLocked(data storeData) error {
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	id, err := s.loadIdentity()
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(s.path), "store-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)

	if err := syscall.Flock(int(tmp.Fd()), syscall.LOCK_EX); err != nil {
		tmp.Close()
		return err
	}

	rec, err := identityRecipient(id)
	if err != nil {
		tmp.Close()
		return err
	}
	w, err := age.Encrypt(tmp, rec)
	if err != nil {
		tmp.Close()
		return err
	}
	enc, err := json.Marshal(data)
	if err != nil {
		w.Close()
		tmp.Close()
		return err
	}
	if _, err := w.Write(enc); err != nil {
		w.Close()
		tmp.Close()
		return err
	}
	if err := w.Close(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, s.path)
}

func identityRecipient(id age.Identity) (age.Recipient, error) {
	switch x := id.(type) {
	case *age.X25519Identity:
		return x.Recipient(), nil
	default:
		return nil, fmt.Errorf("unsupported identity type")
	}
}

func (s *Store) loadIdentity() (age.Identity, error) {
	res, err := ResolveIdentity(context.Background(), IdentityOptions{
		Home:     s.home,
		Config:   s.cfg,
		Security: s.security,
	})
	if errors.Is(err, ErrNoIdentity) {
		return nil, fmt.Errorf("%w", kcerrors.ErrLocked)
	}
	if err != nil {
		return nil, err
	}
	return res.Identity, nil
}

// GenerateKCKey creates a new age identity string for tests/setup.
func GenerateKCKey() (string, error) {
	id, err := age.GenerateX25519Identity()
	if err != nil {
		return "", err
	}
	return id.String(), nil
}

// KeyFingerprint returns a short non-secret identifier for clipboard checksums.
func KeyFingerprint(key string) string {
	sum := sha256.Sum256([]byte(key))
	return hex.EncodeToString(sum[:8])
}
