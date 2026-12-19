package effectgateway

import (
	"errors"
	"os"

	"golang.org/x/sys/unix"
)

// A single delivery journal writer owns publication of each immutable metadata
// file. Its pending name makes a crash before publication fail closed.
func writeDelegatedReleaseMetadata(root, name string, data []byte) error {
	dir, err := openOperationalDirectory(root, false)
	if err != nil {
		return errPrivateFile
	}
	defer dir.Close()

	fd := int(dir.Fd())
	var st unix.Stat_t
	if !errors.Is(unix.Fstatat(fd, name, &st, unix.AT_SYMLINK_NOFOLLOW), os.ErrNotExist) {
		return errPrivateFile
	}
	pending := "." + name + ".pending"
	file, err := openOperationalFile(dir, pending, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL)
	if err != nil {
		return errPrivateFile
	}
	_, writeErr := file.Write(data)
	if errors.Join(writeErr, file.Sync(), file.Close()) != nil ||
		unix.Renameat(fd, pending, fd, name) != nil || dir.Sync() != nil {
		return errPrivateFile
	}
	return nil
}
