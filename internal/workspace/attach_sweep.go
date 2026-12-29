package workspace

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"
)

// UploadRetention is how long an upload directory is kept after its last
// modification before the periodic sweep deletes it.
const UploadRetention = 24 * time.Hour

// The names AttachBase and BeginAttachment give the two directory levels.
var (
	uploadGroupName = regexp.MustCompile(`^[0-9a-f]{16}$`)
	uploadDirName   = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

// SweepUploads deletes `<top>/<hash>/<id>` directories last modified more
// than maxAge before now, except those keep reports as in progress (keep
// receives the absolute path). Only real directories named like uploads are
// entered or deleted; every other file, directory and symlink stays, as do
// top and the hash directories. It returns the number removed and the names
// that could not be removed (relative to top). When top fails the upload
// directory check nothing is deleted and err says why.
func SweepUploads(top string, now time.Time, maxAge time.Duration, keep func(dir string) bool) (removed int, failed []string, err error) {
	rt, err := OpenUploadRoot(top, false)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil, nil // nothing to sweep when the directory does not exist
	}
	if err != nil {
		return 0, nil, err
	}
	defer rt.Close()
	hashes, err := readDirRoot(rt)
	if err != nil {
		return 0, []string{"."}, nil
	}
	for _, h := range hashes {
		if !h.Type().IsDir() || !uploadGroupName.MatchString(h.Name()) {
			continue
		}
		rh, err := openSubDir(rt, h.Name())
		if err != nil {
			failed = append(failed, h.Name())
			continue
		}
		n, bad := sweepHash(rh, filepath.Join(top, h.Name()), now, maxAge, keep)
		_ = rh.Close()
		removed += n
		for _, name := range bad {
			failed = append(failed, filepath.Join(h.Name(), name))
		}
	}
	return removed, failed, nil
}

func sweepHash(rh *os.Root, abs string, now time.Time, maxAge time.Duration, keep func(string) bool) (removed int, failed []string) {
	entries, err := readDirRoot(rh)
	if err != nil {
		return 0, []string{"."}
	}
	for _, e := range entries {
		if !uploadDirName.MatchString(e.Name()) {
			continue
		}
		info, err := rh.Lstat(e.Name())
		if err != nil || !info.IsDir() || now.Sub(info.ModTime()) <= maxAge {
			continue
		}
		if keep(filepath.Join(abs, e.Name())) {
			continue
		}
		if err := rh.RemoveAll(e.Name()); err != nil {
			failed = append(failed, e.Name())
			continue
		}
		removed++
	}
	return removed, failed
}

func readDirRoot(r *os.Root) ([]os.DirEntry, error) {
	f, err := r.Open(".")
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return f.ReadDir(-1)
}
