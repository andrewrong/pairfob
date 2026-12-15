package daemon

import (
	"sync"
	"time"

	"pairfob/internal/workspace"
)

const (
	uploadMaxEntries = 256            // unfinished plus recently finished uploads
	uploadTTL        = 24 * time.Hour // an unfinished upload is dropped after this
	uploadDoneTTL    = time.Hour      // a committed entry stays long enough to transcribe
	uploadChunkBytes = workspace.AttachChunkBytes

	uploadStateUploading = "uploading"
	uploadStateCommitted = "committed"
	uploadStateCancelled = "cancelled"
)

// uploadEntry is one sequential upload: state, bytes received (kept by the
// stage), the declared SHA-256 and the staged file. mu guards the mutable
// fields; the identity fields are set before the entry is published.
type uploadEntry struct {
	mu          sync.Mutex
	uploadID    string
	deviceID    string
	paneID      string
	root        string // canonical pane root the file is stored for
	sessionName string
	name        string
	mime        string
	sha256      string
	size        int64
	state       string
	stage       *workspace.AttachStage
	finalRel    string
	finalPath   string
	timer       *time.Timer
}

func (u *uploadEntry) offset() int64 {
	if u.stage == nil {
		if u.state == uploadStateCommitted {
			return u.size
		}
		return 0
	}
	return u.stage.Wrote()
}

// result is the receipt shape phones parse. The caller holds u.mu.
func (u *uploadEntry) result() map[string]any {
	out := map[string]any{
		"upload_id": u.uploadID, "state": u.state, "offset": u.offset(),
		"size": u.size, "sha256": u.sha256, "chunk_bytes": uploadChunkBytes,
	}
	if u.state == uploadStateCommitted {
		out["path"] = u.finalPath
		out["relative_path"] = u.finalRel
		out["name"] = u.name
		out["mime"] = u.mime
	}
	return out
}

// abortLocked drops the staged file of an unfinished upload. The caller holds u.mu.
func (u *uploadEntry) abortLocked(state string) {
	if u.stage != nil {
		u.stage.Abort()
		u.stage = nil
	}
	u.state = state
}

type uploadRegistry struct {
	mu     sync.Mutex
	byKey  map[string]*uploadEntry
	closed bool
}

func newUploadRegistry() *uploadRegistry {
	return &uploadRegistry{byKey: map[string]*uploadEntry{}}
}

func uploadKey(deviceID, uploadID string) string { return deviceID + "\x00" + uploadID }

func (r *uploadRegistry) lookup(deviceID, uploadID string) *uploadEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.byKey[uploadKey(deviceID, uploadID)]
}

// add publishes entry unless the key exists (existing is returned) or the
// registry is full or closed (wire holds the error code).
func (r *uploadRegistry) add(entry *uploadEntry) (existing *uploadEntry, wire string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil, "unavailable"
	}
	key := uploadKey(entry.deviceID, entry.uploadID)
	if old := r.byKey[key]; old != nil {
		return old, ""
	}
	if len(r.byKey) >= uploadMaxEntries {
		return nil, "rate_limited"
	}
	r.byKey[key] = entry
	return nil, ""
}

func (r *uploadRegistry) remove(entry *uploadEntry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.byKey[uploadKey(entry.deviceID, entry.uploadID)] == entry {
		delete(r.byKey, uploadKey(entry.deviceID, entry.uploadID))
	}
}

// expireUpload forgets an entry after uploadTTL and drops its staged file when the
// upload never finished. A committed file is left in place.
func (e *Engine) expireUpload(entry *uploadEntry) {
	entry.mu.Lock()
	if entry.state == uploadStateUploading {
		entry.abortLocked(uploadStateCancelled)
	}
	entry.mu.Unlock()
	e.uploads.remove(entry)
}

// CloseUploads stops accepting uploads and removes unfinished staging.
func (e *Engine) CloseUploads() {
	r := e.uploads
	r.mu.Lock()
	r.closed = true
	entries := make([]*uploadEntry, 0, len(r.byKey))
	for _, entry := range r.byKey {
		entries = append(entries, entry)
	}
	r.byKey = map[string]*uploadEntry{}
	r.mu.Unlock()
	for _, entry := range entries {
		entry.mu.Lock()
		if entry.timer != nil {
			entry.timer.Stop()
		}
		if entry.state == uploadStateUploading {
			entry.abortLocked(uploadStateCancelled)
		}
		entry.mu.Unlock()
	}
}
