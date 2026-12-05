// Package logfile appends JSONL-style audit lines with size-based rotation.
//
// Login, passkey and read-audit logs never contain secret values, but they can
// still grow without bound. Rotation keeps one previous file (path.1), which is
// enough for local diagnostics and keeps the on-disk set bounded.
package logfile

import (
	"bytes"
	"os"

	"github.com/camem2442/keycli/internal/statefile"
)

// DefaultMaxBytes is the rotation threshold for logs that do not configure one.
const DefaultMaxBytes int64 = 5 * 1024 * 1024

// AppendLine appends one line to path, rotating the current file to path.1
// when it is at least maxBytes. A missing trailing newline is added.
//
// Append and rotation run under the same sidecar flock as other state writers,
// so two processes cannot rotate the file while the other is appending. A
// process running an older keycli that appends without this lock is outside
// that guarantee.
func AppendLine(path string, line []byte, maxBytes int64, perm os.FileMode) error {
	if maxBytes <= 0 {
		maxBytes = DefaultMaxBytes
	}
	if perm == 0 {
		perm = 0o600
	}
	return statefile.WithLock(path, func() error {
		if err := rotate(path, maxBytes); err != nil {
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

func rotate(path string, maxBytes int64) error {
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
	// os.Rename replaces the previous archive atomically on the platforms
	// keycli ships (macOS, Linux). A failed rename leaves both the current log
	// and the previous archive intact, so there is no destructive fallback.
	return os.Rename(path, path+".1")
}
