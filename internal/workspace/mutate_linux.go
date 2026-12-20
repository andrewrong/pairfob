package workspace

import (
	"errors"

	"golang.org/x/sys/unix"
)

func mutateFileAt(fd int, name, newName string, rename bool) error {
	if rename {
		err := unix.Renameat2(fd, name, fd, newName, unix.RENAME_NOREPLACE)
		if errors.Is(err, unix.ENOTSUP) || errors.Is(err, unix.EINVAL) {
			return renameNoReplaceFallback(fd, name, newName)
		}
		return err
	}
	return unix.Unlinkat(fd, name, 0)
}
