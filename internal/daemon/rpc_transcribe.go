package daemon

import (
	"context"
	"errors"
	"os"
	"strings"
	"time"
)

// rpcTranscribeAudio sends a committed audio upload of this device to the
// configured typeless endpoint and replies with its text. The recording is
// deleted afterwards whether or not transcription succeeded.
func (e *Engine) rpcTranscribeAudio(s *sess, id string, params []byte) {
	var p struct {
		UploadID string `json:"upload_id"`
	}
	if badParams(params, &p) || !uploadIDPattern.MatchString(p.UploadID) {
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
	text, err := transcribeFile(context.Background(), base, transcribeAPIKey(), path, sleep)
	_ = os.Remove(path) // only the text is kept; delete before replying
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

// claimRecording validates that the entry is a committed audio upload and
// returns its file path, or a wire error code and message.
func (e *Engine) claimRecording(entry *uploadEntry) (path, code, msg string) {
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.expired {
		return "", "workspace_not_found", "upload handle is no longer available"
	}
	if entry.state != uploadStateCommitted || entry.finalPath == "" {
		return "", "conflict", "upload is not committed"
	}
	if !strings.HasPrefix(strings.ToLower(entry.mime), "audio/") {
		return "", "invalid_argument", "upload is not audio"
	}
	if _, err := os.Stat(entry.finalPath); err != nil {
		return "", "workspace_not_found", "recording is no longer available"
	}
	return entry.finalPath, "", ""
}
