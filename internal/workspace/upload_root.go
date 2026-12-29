package workspace

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// ErrUploadDirUnsafe is returned when a directory of the upload tree is not
// one this user can safely write to or delete from.
var ErrUploadDirUnsafe = errors.New("upload directory is unsafe")

// OpenUploadRoot is the only way into the upload directory. It returns dir as
// an os.Root after checking that dir itself (not its parents) is a real
// directory. With create, a missing dir is made with mode 0700; without, a
// missing dir reports fs.ErrNotExist.
func OpenUploadRoot(dir string, create bool) (*os.Root, error) {
	dir = filepath.Clean(dir)
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) && create {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, fmt.Errorf("create upload directory: %w", err)
		}
		info, err = os.Lstat(dir)
	}
	if err != nil {
		return nil, fmt.Errorf("check upload directory: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%w: %s is a symlink or not a directory", ErrUploadDirUnsafe, dir)
	}
	if err := checkOwner(info, os.Getuid()); err != nil {
		return nil, fmt.Errorf("%w: %s: %w", ErrUploadDirUnsafe, dir, err)
	}
	rt, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open upload directory: %w", err)
	}
	if err := sameDir(rt, info); err != nil {
		_ = rt.Close()
		return nil, err
	}
	if err := tighten(rt, info.Mode()); err != nil {
		_ = rt.Close()
		return nil, err
	}
	return rt, nil
}

// checkOwner requires info to belong to the user uid.
func checkOwner(info fs.FileInfo, uid int) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return errors.New("owner is unknown")
	}
	if int(stat.Uid) != uid {
		return fmt.Errorf("owned by uid %d, not by the current user", stat.Uid)
	}
	return nil
}

// tighten takes group and other access away from the upload root.
func tighten(rt *os.Root, mode fs.FileMode) error {
	if mode.Perm()&0o077 == 0 {
		return nil
	}
	dir, err := rt.Open(".")
	if err != nil {
		return fmt.Errorf("open upload directory: %w", err)
	}
	defer dir.Close()
	if err := dir.Chmod(0o700); err != nil {
		return fmt.Errorf("restrict upload directory: %w", err)
	}
	return nil
}

// openSubDir opens a directory of the upload tree one level below parent. A
// symlink there is refused, not followed, wherever it points.
func openSubDir(parent *os.Root, name string) (*os.Root, error) {
	info, err := parent.Lstat(name)
	if err != nil {
		return nil, fmt.Errorf("check upload directory: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%w: %s is a symlink or not a directory", ErrUploadDirUnsafe, filepath.Join(parent.Name(), name))
	}
	rt, err := parent.OpenRoot(name)
	if err != nil {
		return nil, fmt.Errorf("open upload directory: %w", err)
	}
	if err := sameDir(rt, info); err != nil {
		_ = rt.Close()
		return nil, err
	}
	return rt, nil
}

// openUploadDir walks `<base>/<id>` from the upload root, where base is an
// attachment base: `<upload root>/<hash>`.
func openUploadDir(base, id string) (*os.Root, error) {
	top, err := OpenUploadRoot(filepath.Dir(base), false)
	if err != nil {
		return nil, err
	}
	defer top.Close()
	group, err := openSubDir(top, filepath.Base(base))
	if err != nil {
		return nil, err
	}
	defer group.Close()
	return openSubDir(group, id)
}

// OpenUploadDirOf opens the upload directory holding the committed file at
// path (`<upload root>/<hash>/<id>/<name>`), checking all three levels.
func OpenUploadDirOf(path string) (*os.Root, error) {
	dir := filepath.Dir(path)
	return openUploadDir(filepath.Dir(dir), filepath.Base(dir))
}

// sameDir requires the opened directory to be the one that was checked.
func sameDir(rt *os.Root, checked fs.FileInfo) error {
	opened, err := rt.Stat(".")
	if err != nil {
		return fmt.Errorf("stat upload directory: %w", err)
	}
	if !os.SameFile(checked, opened) {
		return fmt.Errorf("%w: %s changed while it was opened", ErrUploadDirUnsafe, rt.Name())
	}
	return nil
}
