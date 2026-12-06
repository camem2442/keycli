// Package logfile appends JSONL-style audit lines with size-based rotation.
//
// Login, passkey and read-audit logs never contain secret values, but they can
// still grow without bound. Rotation keeps a bounded number of previous files
// (path.1, path.2 by default), which is enough for local diagnostics.
package logfile

import (
	"bytes"
	"os"
	"strconv"

	"github.com/camem2442/keycli/internal/statefile"
)

const (
	// DefaultMaxBytes is the rotation threshold for logs that do not
	// configure one.
	DefaultMaxBytes int64 = 5 * 1024 * 1024
	// DefaultKeep is the number of rotated archives kept besides the current
	// log. Two generations cover a rotation that happens while the previous
	// one is still being read.
	DefaultKeep = 2
)

// AppendLine appends one line to path with DefaultKeep archives.
func AppendLine(path string, line []byte, maxBytes int64, perm os.FileMode) error {
	return AppendLineKeep(path, line, maxBytes, DefaultKeep, perm)
}

// AppendLineKeep appends one line to path, rotating the current file to path.1
// and shifting older archives up to path.keep when the current file is at
// least maxBytes. A missing trailing newline is added.
//
// Append and rotation run under the same sidecar flock as other state writers,
// so two processes cannot rotate the file while the other is appending. A
// process running an older keycli that appends without this lock is outside
// that guarantee. Archives left by an earlier, larger keep count are not
// proactively deleted; they simply stop receiving data.
//
// The active log is never renamed until every older archive has been shifted,
// so it survives a failed rotation. A failure after a successful shift can
// leave the archive set partially advanced (and may have evicted the oldest
// generation); the active log is still intact.
func AppendLineKeep(path string, line []byte, maxBytes int64, keep int, perm os.FileMode) error {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	if keep <= 0 {
		keep = DefaultKeep
	}
	if perm == 0 {
		perm = 0o600
	}
	return statefile.WithLock(path, func() error {
		if err := rotate(path, maxBytes, keep); err != nil {
			return err
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, perm)
		if err != nil {
			return err
		}
		if err := f.Chmod(perm); err != nil {
			_ = f.Close()
			return err
		}
		if _, err := f.Write(line); err != nil {
			_ = f.Close()
			return err
		}
		if !bytes.HasSuffix(line, []byte{'\n'}) {
			if _, err := f.Write([]byte{'\n'}); err != nil {
				_ = f.Close()
				return err
			}
		}
		return f.Close()
	})
}

func rotate(path string, maxBytes int64, keep int) error {
	return rotateWith(path, maxBytes, keep, os.Rename)
}

// rotateWith is rotate with an injectable rename so tests can exercise a
// failure between two archive shifts.
func rotateWith(path string, maxBytes int64, keep int, rename func(string, string) error) error {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Size() < maxBytes {
		return nil
	}
	// Shift from the oldest archive down, so the current log is renamed last
	// and stays intact if any earlier step fails. os.Rename replaces an
	// existing target atomically on the platforms keycli ships (macOS,
	// Linux), so the oldest generation is evicted by the replace itself.
	for i := keep; i > 1; i-- {
		src, dst := archiveName(path, i-1), archiveName(path, i)
		if err := rename(src, dst); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return err
		}
	}
	return rename(path, archiveName(path, 1))
}

func archiveName(path string, generation int) string {
	return path + "." + strconv.Itoa(generation)
}
