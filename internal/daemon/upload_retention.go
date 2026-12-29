package daemon

import (
	"log"
	"path/filepath"
	"time"

	"pairfob/internal/workspace"
)

const uploadSweepInterval = time.Hour

// SweepUploads deletes upload directories older than workspace.UploadRetention
// from the upload directory, and from the legacy default directory when
// PAIRFOB_UPLOAD_DIR relocated it. Uploads still in progress are kept.
func (e *Engine) SweepUploads(now time.Time) {
	tops := []string{workspace.DefaultUploadDir()}
	if top, err := workspace.UploadDir(); err == nil && top != tops[0] {
		tops = append([]string{top}, tops...)
	}
	active := e.activeUploadDirs()
	keep := func(dir string) bool { return active[dir] }
	for _, top := range tops {
		_, failed, err := workspace.SweepUploads(top, now, workspace.UploadRetention, keep)
		if err != nil {
			log.Printf("upload cleanup skipped: %v", err)
		}
		for _, name := range failed {
			log.Printf("upload cleanup failed: %s", name)
		}
	}
}

// activeUploadDirs lists the staging directories of unfinished uploads.
func (e *Engine) activeUploadDirs() map[string]bool {
	r := e.uploads
	r.mu.Lock()
	entries := make([]*uploadEntry, 0, len(r.byKey))
	for _, entry := range r.byKey {
		entries = append(entries, entry)
	}
	r.mu.Unlock()
	active := map[string]bool{}
	for _, entry := range entries {
		entry.mu.Lock()
		if entry.state == uploadStateUploading && entry.stage != nil {
			if base, err := workspace.AttachBase(entry.root); err == nil {
				active[filepath.Join(base, entry.stage.Dir())] = true
			}
		}
		entry.mu.Unlock()
	}
	return active
}

// RunUploadSweeps sweeps now and then every hour until stop is closed.
func (e *Engine) RunUploadSweeps(stop <-chan struct{}) {
	e.SweepUploads(time.Now())
	tick := time.NewTicker(uploadSweepInterval)
	defer tick.Stop()
	for {
		select {
		case <-stop:
			return
		case t := <-tick.C:
			e.SweepUploads(t)
		}
	}
}
