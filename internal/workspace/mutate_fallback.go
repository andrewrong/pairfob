package workspace

import "golang.org/x/sys/unix"

// renameNoReplaceFallback is for filesystems without an atomic no-replace
// rename: the destination is claimed with a hard link, which never overwrites,
// then the old name is removed.
func renameNoReplaceFallback(fd int, name, newName string) error {
	if err := unix.Linkat(fd, name, fd, newName, 0); err != nil {
		return err
	}
	return unix.Unlinkat(fd, name, 0)
}
