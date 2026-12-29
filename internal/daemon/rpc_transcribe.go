package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"pairfob/internal/workspace"
)

const clientTimingMaxMS = 600000

// clientTiming is what the phone measured itself; both fields are optional
// on the wire but must be present together when the object is sent.
type clientTiming struct {
	RecordMS *int64 `json:"record_ms"`
	UploadMS *int64 `json:"upload_ms"`
}

func (c *clientTiming) valid() bool {
	if c == nil {
		return true
	}
	for _, v := range []*int64{c.RecordMS, c.UploadMS} {
		if v == nil || *v < 0 || *v > clientTimingMaxMS {
			return false
		}
	}
	return true
}

// rpcTranscribeAudio sends a committed audio upload of this device to the
// configured typeless endpoint and replies with its text. The recording is
// deleted afterwards whether or not transcription succeeded.
func (e *Engine) rpcTranscribeAudio(s *sess, id string, params []byte) {
	started := time.Now()
	var p struct {
		UploadID     string        `json:"upload_id"`
		ClientTiming *clientTiming `json:"client_timing"`
	}
	if badParams(params, &p) || !uploadIDPattern.MatchString(p.UploadID) || !p.ClientTiming.valid() {
		e.replyErr(s, id, "invalid_argument", "invalid transcribe request")
		return
	}
	base := transcribeEndpoint()
	if base == "" {
		e.replyErr(s, id, "unsupported", "transcription is disabled")
		return
	}
	entry := e.uploads.lookup(s.deviceID, p.UploadID)
	if entry == nil {
		e.replyErr(s, id, "workspace_not_found", "upload handle is no longer available")
		return
	}
	path, code, msg := e.claimRecording(entry)
	if code != "" {
		e.replyErr(s, id, code, msg)
		return
	}
	sleep := e.transcribeSleep
	if sleep == nil {
		sleep = time.Sleep
	}
	requestID := newRequestID()
	ids := e.newTranscribeIDs()
	reqStart := time.Now()
	var text string
	var status int
	var size int64
	// Reading and deleting use this one handle, so a directory replaced while
	// the request is in flight redirects neither.
	name := filepath.Base(path)
	dir, err := workspace.OpenUploadDirOf(path)
	if err != nil {
		err = fmt.Errorf("%w: %w", errTranscribeFailed, err)
	} else {
		defer dir.Close()
		size = recordingSize(dir, name)
		text, status, err = transcribeFile(context.Background(), base, transcribeAPIKey(), dir, name, requestID, ids.traceparent(), sleep)
	}
	reqEnd := time.Now()
	if dir != nil {
		_ = dir.Remove(name) // only the text is kept; delete before replying
	}
	e.exportTranscribeTrace(transcribeTrace{
		timing: p.ClientTiming, started: started, reqStart: reqStart, reqEnd: reqEnd,
		requestID: requestID, ids: ids, status: status, bytes: size, mime: recordingMime(entry),
		chars: utf8.RuneCountInString(text), err: err,
	})
	switch {
	case err == nil:
		e.reply(s, id, map[string]any{"text": text})
	case errors.Is(err, errTranscribeBusy):
		e.replyErr(s, id, "transcribe_busy", "transcription engine is busy")
	case errors.Is(err, errTranscribeUnavailable):
		e.replyErr(s, id, "transcribe_unavailable", "transcription endpoint is unreachable")
	default:
		e.replyErr(s, id, "transcribe_failed", "transcription failed")
	}
}

// recordingMime is the media type of the upload without its parameters.
func recordingMime(entry *uploadEntry) string {
	entry.mu.Lock()
	mime := strings.ToLower(entry.mime)
	entry.mu.Unlock()
	if i := strings.IndexByte(mime, ';'); i >= 0 {
		mime = strings.TrimSpace(mime[:i])
	}
	return mime
}

func recordingSize(dir *os.Root, name string) int64 {
	st, err := dir.Lstat(name)
	if err != nil {
		return 0
	}
	return st.Size()
}

// claimRecording validates that the entry is a committed audio upload and
// returns its file path, or a wire error code and message.
func (e *Engine) claimRecording(entry *uploadEntry) (path, code, msg string) {
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.state != uploadStateCommitted || entry.finalPath == "" {
		return "", "conflict", "upload is not committed"
	}
	if !strings.HasPrefix(strings.ToLower(entry.mime), "audio/") {
		return "", "invalid_argument", "upload is not audio"
	}
	if _, err := os.Lstat(entry.finalPath); err != nil {
		return "", "workspace_not_found", "recording is no longer available"
	}
	return entry.finalPath, "", ""
}
