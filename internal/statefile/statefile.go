// Package statefile writes small keycli state files atomically and serializes
// read-modify-write cycles across processes.
//
// State files such as config.toml, passkeys.json and otp-state.json are the
// trust inputs or metadata for later commands. A crash or a concurrent writer
// must not leave a truncated document behind.
package statefile

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"

	"github.com/gofrs/flock"
)

// WriteAtomic replaces path with data using a temporary file in the same
// directory, fsync, rename and a best-effort parent-directory fsync.
//
// The temporary file is created with perm and removed on every error path.
// The caller is responsible for the content; WriteAtomic never appends.
func WriteAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(name, path); err != nil {
		return err
	}
	return syncDir(dir)
}

// WriteAtomicString is WriteAtomic for text documents.
func WriteAtomicString(path string, data string, perm os.FileMode) error {
	return WriteAtomic(path, []byte(data), perm)
}

// syncDir makes the rename durable. Directory fsync is unsupported on some
// platforms and filesystems; those errors are ignored because the rename
// itself already happened atomically.
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	if err := d.Sync(); err != nil && !errors.Is(err, syscall.EINVAL) && !errors.Is(err, syscall.ENOTSUP) {
		return err
	}
	return nil
}

// WithLock runs fn while holding an exclusive advisory lock on path+".lock".
// The lock file is a sidecar because the target itself is replaced by rename.
func WithLock(path string, fn func() error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	lock := flock.New(path + ".lock")
	if err := lock.Lock(); err != nil {
		return err
	}
	defer func() { _ = lock.Unlock() }()
	return fn()
}
