package workspace

import (
	"os"
	"path/filepath"
	"time"
)

// UploadRetention is how long an upload directory is kept after its last
// modification before the periodic sweep deletes it.
const UploadRetention = 24 * time.Hour

// SweepUploads deletes `<top>/<hash>/<id>` directories last modified more
// than maxAge before now, except those keep reports as in progress (keep
// receives the absolute path). Everything goes through os.Root, so symlinks
// are never followed and nothing outside top is touched; top itself and the
// hash directories stay. It returns the number removed and the names that
// could not be removed (relative to top).
func SweepUploads(top string, now time.Time, maxAge time.Duration, keep func(dir string) bool) (removed int, failed []string) {
	rt, err := os.OpenRoot(top)
	if err != nil {
		return 0, nil // nothing to sweep when the directory does not exist
	}
	defer rt.Close()
	hashes, err := readDirRoot(rt)
	if err != nil {
		return 0, []string{"."}
	}
	for _, h := range hashes {
		if !h.Type().IsDir() {
			continue
		}
		rh, err := rt.OpenRoot(h.Name())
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
	return removed, failed
}

func sweepHash(rh *os.Root, abs string, now time.Time, maxAge time.Duration, keep func(string) bool) (removed int, failed []string) {
	entries, err := readDirRoot(rh)
	if err != nil {
		return 0, []string{"."}
	}
	for _, e := range entries {
		info, err := rh.Lstat(e.Name())
		if err != nil || now.Sub(info.ModTime()) <= maxAge {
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
