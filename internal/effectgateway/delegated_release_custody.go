package effectgateway

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// The journal writer lock serializes metadata publication. Only original
// checkpoints are replaceable before admission or to record the final fence.
func writeDelegatedReleaseMetadata(root, name string, data []byte, replace bool) error {
	dir, err := openOperationalDirectory(root, false)
	if err != nil {
		return errPrivateFile
	}
	defer dir.Close()

	fd := int(dir.Fd())
	var st unix.Stat_t
	if !replace && !errors.Is(unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW), os.ErrNotExist) {
		return errPrivateFile
	}
	var nonce [16]byte
	if _, err := rand.Read(nonce[:]); err != nil {
		return errPrivateFile
	}
	pending := ".release-" + hex.EncodeToString(nonce[:])
	file, err := openOperationalFile(dir, pending, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL)
	if err != nil {
		return errPrivateFile
	}
	defer func() { _ = unix.Unlinkat(fd, pending, 0) }()
	_, writeErr := file.Write(data)
	if errors.Join(writeErr, file.Sync(), file.Close()) != nil ||
		unix.Renameat(fd, pending, fd, name) != nil || dir.Sync() != nil {
		return errPrivateFile
	}
	return nil
}
