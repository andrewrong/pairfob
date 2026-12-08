package workspace

import (
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
)

var ErrConflict = errors.New("file changed or destination exists")
var ErrMutationUnknown = errors.New("file operation outcome is unknown")

// MutateFile pins the parent directory before touching a name. All path
// components must be ordinary directories; symlinks and Git metadata are excluded.
func MutateFile(root, expectedRoot, relative, newName, revision string, size, modifiedMS int64, rename bool) error {
	canonical, err := canonicalRoot(root)
	if err != nil {
		return err
	}
	if canonical != expectedRoot {
		return ErrInvalidPath
	}
	clean, err := cleanRelative(relative)
	if err != nil || clean == "" || clean != relative || strings.Contains(relative, "\\") {
		return ErrInvalidPath
	}
	components := strings.Split(clean, "/")
	for _, component := range components {
		if strings.EqualFold(component, ".git") {
			return ErrInvalidPath
		}
	}
	if rename {
		name, nameErr := cleanRelative(newName)
		if strings.EqualFold(newName, ".git") || nameErr != nil || name == "" || name != newName || strings.ContainsAny(newName, "/\\") || len(newName) > 255 {
			return ErrInvalidPath
		}
	}
	// Open the canonical root once, then resolve everything below it by
	// descriptor. Ancestors of the root are only traversed, never opened for
	// reading, so a sandbox that denies reading them still allows this.
	rootFd, err := unix.Open(canonical, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return ErrInvalidPath
	}
	dir := os.NewFile(uintptr(rootFd), canonical)
	defer func() { dir.Close() }()
	// A root ancestor swapped for a symlink around the open must not redirect the
	// mutation: the pinned descriptor must still be what the canonical path names.
	var pinned, named unix.Stat_t
	if err := unix.Fstat(int(dir.Fd()), &pinned); err != nil {
		return err
	}
	again, err := canonicalRoot(root)
	if err != nil || again != canonical {
		return ErrInvalidPath
	}
	if err := unix.Lstat(canonical, &named); err != nil || named.Dev != pinned.Dev || named.Ino != pinned.Ino {
		return ErrInvalidPath
	}
	for _, component := range components[:len(components)-1] {
		fd, openErr := unix.Openat(int(dir.Fd()), component, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
		if openErr != nil {
			return ErrInvalidPath
		}
		next := os.NewFile(uintptr(fd), component)
		dir.Close()
		dir = next
	}
	name := filepath.Base(clean)
	var stat unix.Stat_t
	if err := unix.Fstatat(int(dir.Fd()), name, &stat, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		return err
	}
	if stat.Mode&unix.S_IFMT != unix.S_IFREG {
		return ErrInvalidPath
	}
	if revision != fileRevision(uint64(stat.Dev), uint64(stat.Ino), stat.Size, stat.Mtim.Sec, stat.Mtim.Nsec) || stat.Size != size || stat.Mtim.Sec*1000+stat.Mtim.Nsec/1_000_000 != modifiedMS {
		return ErrConflict
	}
	if rename && name == newName {
		return ErrConflict
	}
	err = mutateFileAt(int(dir.Fd()), name, newName, rename)
	if errors.Is(err, unix.EIO) || errors.Is(err, unix.ESTALE) {
		return errors.Join(ErrMutationUnknown, err)
	}
	return err
}
