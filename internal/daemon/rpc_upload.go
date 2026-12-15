package daemon

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"time"

	"pairfob/internal/workspace"
)

func (s *sess) liveDevice(e *Engine) bool {
	if s == nil {
		return false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return s.state == "established" && e.sessions[s.routeID] == s
}

func (e *Engine) dispatchUpload(s *sess, id, op string, params json.RawMessage) {
	switch op {
	case "WorkspaceUploadBeginV2":
		e.rpcUploadBegin(s, id, params)
	case "WorkspaceUploadWriteV2":
		e.rpcUploadWrite(s, id, params)
	case "WorkspaceUploadStatusV2":
		e.rpcUploadStatus(s, id, params)
	case "WorkspaceUploadCommitV2":
		e.rpcUploadCommit(s, id, params)
	case "WorkspaceUploadCancelV2":
		e.rpcUploadCancel(s, id, params)
	default:
		e.replyErr(s, id, "unknown_op", op)
	}
}

// replyUploadErr maps store errors to the wire vocabulary.
func (e *Engine) replyUploadErr(s *sess, id string, err error) {
	switch {
	case errors.Is(err, workspace.ErrInvalidPath):
		e.replyErr(s, id, "forbidden", "attachment path is outside the allowed root")
	case errors.Is(err, workspace.ErrNotFound), errors.Is(err, workspace.ErrNotDirectory):
		e.replyErr(s, id, "workspace_not_found", "workspace upload is no longer available")
	case errors.Is(err, workspace.ErrTooLarge):
		e.replyErr(s, id, "too_large", "upload exceeds the size limit")
	case errors.Is(err, workspace.ErrInvalidRange), errors.Is(err, workspace.ErrAttachType), errors.Is(err, workspace.ErrChecksum):
		e.replyErr(s, id, "invalid_argument", "the upload does not match its declaration")
	case errors.Is(err, workspace.ErrConflict):
		e.replyErr(s, id, "conflict", "the upload offset or state conflicts")
	default:
		e.replyErr(s, id, "internal", "workspace upload failed")
	}
}

// uploadRoot resolves the live pane root and requires it to be an allowed root.
func (e *Engine) uploadRoot(s *sess, id string, p workspacePaneParams) (string, bool) {
	if invalidSession(p.Session) || !validID(p.PaneID) {
		e.replyErr(s, id, "invalid_argument", "invalid upload pane")
		return "", false
	}
	root, err := e.workspaceRoot(p.Session, p.PaneID)
	if err == nil {
		if err = e.pathAllowed(p.Session, root, false); err != nil {
			err = workspace.ErrInvalidPath
		}
	}
	if err != nil {
		e.replyWorkspaceErr(s, id, err)
		return "", false
	}
	return root, true
}

// ownedEntry finds the upload of this device and checks it belongs to the
// pane and runtime session named in the request.
func (e *Engine) ownedEntry(s *sess, id string, p workspacePaneParams, uploadID string) *uploadEntry {
	entry := e.uploads.lookup(s.deviceID, uploadID)
	if entry == nil {
		e.replyErr(s, id, "workspace_not_found", "upload handle is no longer available")
		return nil
	}
	if entry.paneID != p.PaneID || entry.sessionName != runtimeSession(p.Session).Name {
		e.replyErr(s, id, "forbidden", "upload is bound to a different pane or session")
		return nil
	}
	return entry
}

type uploadBeginParams struct {
	workspacePaneParams
	UploadID    string `json:"upload_id"`
	OperationID string `json:"operation_id"`
	Name        string `json:"name"`
	Size        *int64 `json:"size"`
	SHA256      string `json:"sha256"`
	Mime        string `json:"mime"`
}

func (e *Engine) rpcUploadBegin(s *sess, id string, params json.RawMessage) {
	var p uploadBeginParams
	if badParams(params, &p) || !uploadIDPattern.MatchString(p.UploadID) || !operationName.MatchString(p.OperationID) || !validDisplayName(p.Name) || !validMime(p.Mime) || !uploadSHA256Pattern.MatchString(p.SHA256) || p.Size == nil || *p.Size < 0 {
		e.replyErr(s, id, "invalid_argument", "invalid upload begin request")
		return
	}
	if *p.Size > workspace.AttachMaxFileBytes {
		e.replyErr(s, id, "too_large", "file exceeds the per-file upload limit")
		return
	}
	if !s.liveDevice(e) {
		e.replyErr(s, id, "forbidden", "session is no longer established")
		return
	}
	root, ok := e.uploadRoot(s, id, p.workspacePaneParams)
	if !ok {
		return
	}
	entry := &uploadEntry{
		uploadID: p.UploadID, deviceID: s.deviceID, paneID: p.PaneID,
		sessionName: runtimeSession(p.Session).Name, name: p.Name, mime: p.Mime,
		sha256: p.SHA256, size: *p.Size, state: uploadStateUploading, root: root,
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	existing, wire := e.uploads.add(entry)
	if wire != "" {
		e.replyErr(s, id, wire, "the daemon cannot take another upload right now")
		return
	}
	if existing != nil {
		e.replyExistingBegin(s, id, existing, entry)
		return
	}
	stage, err := workspace.BeginAttachment(root, p.Mime, *p.Size)
	if err != nil {
		e.uploads.remove(entry)
		e.replyUploadErr(s, id, err)
		return
	}
	entry.stage = stage
	entry.timer = time.AfterFunc(uploadTTL, func() { e.expireUpload(entry) })
	e.reply(s, id, entry.result())
}

// replyExistingBegin answers a repeated Begin: the same declaration of an
// upload that has not received data yet is acknowledged, anything else conflicts.
func (e *Engine) replyExistingBegin(s *sess, id string, existing, fresh *uploadEntry) {
	existing.mu.Lock()
	defer existing.mu.Unlock()
	same := existing.paneID == fresh.paneID && existing.sessionName == fresh.sessionName && existing.name == fresh.name &&
		existing.mime == fresh.mime && existing.sha256 == fresh.sha256 && existing.size == fresh.size
	if !same || existing.state != uploadStateUploading || existing.offset() != 0 {
		e.replyErr(s, id, "conflict", "this upload is already in progress")
		return
	}
	e.reply(s, id, existing.result())
}

func (e *Engine) rpcUploadWrite(s *sess, id string, params json.RawMessage) {
	var p struct {
		workspacePaneParams
		UploadID    string `json:"upload_id"`
		OperationID string `json:"operation_id"`
		Offset      *int64 `json:"offset"`
		DataB64     string `json:"data_b64"`
	}
	if badParams(params, &p) || !uploadIDPattern.MatchString(p.UploadID) || !operationName.MatchString(p.OperationID) || invalidSession(p.Session) || !validID(p.PaneID) || p.Offset == nil || *p.Offset < 0 {
		e.replyErr(s, id, "invalid_argument", "invalid upload write request")
		return
	}
	data, err := decodeUploadData(p.DataB64)
	if err != nil {
		e.replyErr(s, id, "invalid_argument", "invalid upload chunk encoding")
		return
	}
	if !s.liveDevice(e) {
		e.replyErr(s, id, "forbidden", "session is no longer established")
		return
	}
	entry := e.ownedEntry(s, id, p.workspacePaneParams, p.UploadID)
	if entry == nil {
		return
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.state != uploadStateUploading || entry.stage == nil {
		e.replyUploadErr(s, id, workspace.ErrConflict)
		return
	}
	if err := entry.stage.WriteAt(*p.Offset, data); err != nil {
		e.replyUploadErr(s, id, err)
		return
	}
	e.reply(s, id, entry.result())
}

func (e *Engine) rpcUploadStatus(s *sess, id string, params json.RawMessage) {
	var p struct {
		workspacePaneParams
		UploadID string `json:"upload_id"`
	}
	if badParams(params, &p) || !uploadIDPattern.MatchString(p.UploadID) || invalidSession(p.Session) || !validID(p.PaneID) {
		e.replyErr(s, id, "invalid_argument", "invalid upload status request")
		return
	}
	entry := e.ownedEntry(s, id, p.workspacePaneParams, p.UploadID)
	if entry == nil {
		return
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	e.reply(s, id, entry.result())
}

type uploadFinishParams struct {
	workspacePaneParams
	UploadID    string `json:"upload_id"`
	OperationID string `json:"operation_id"`
}

func (e *Engine) finishEntry(s *sess, id string, params json.RawMessage) (*uploadEntry, bool) {
	var p uploadFinishParams
	if badParams(params, &p) || !uploadIDPattern.MatchString(p.UploadID) || !operationName.MatchString(p.OperationID) || invalidSession(p.Session) || !validID(p.PaneID) {
		e.replyErr(s, id, "invalid_argument", "invalid upload request")
		return nil, false
	}
	entry := e.ownedEntry(s, id, p.workspacePaneParams, p.UploadID)
	return entry, entry != nil
}

func (e *Engine) rpcUploadCommit(s *sess, id string, params json.RawMessage) {
	entry, ok := e.finishEntry(s, id, params)
	if !ok {
		return
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	switch entry.state {
	case uploadStateCommitted:
		e.reply(s, id, entry.result()) // a lost reply is answered again
		return
	case uploadStateCancelled:
		e.replyUploadErr(s, id, workspace.ErrConflict)
		return
	}
	if !s.liveDevice(e) {
		e.replyErr(s, id, "forbidden", "session is no longer established")
		return
	}
	rel, err := entry.stage.Commit(entry.sha256)
	if err != nil {
		if errors.Is(err, workspace.ErrChecksum) {
			entry.stage = nil
			entry.state = uploadStateCancelled
		}
		e.replyUploadErr(s, id, err)
		return
	}
	base, err := workspace.AttachBase(entry.root)
	if err != nil {
		e.replyUploadErr(s, id, err)
		return
	}
	entry.stage = nil
	entry.state = uploadStateCommitted
	entry.finalRel = rel
	entry.finalPath = filepath.Join(base, filepath.FromSlash(rel))
	if entry.timer != nil {
		entry.timer.Reset(uploadDoneTTL)
	}
	e.audit("workspace_upload_commit", map[string]any{
		"device_id": s.deviceID, "path": entry.finalPath, "size": entry.size, "sha256": entry.sha256,
	})
	e.reply(s, id, entry.result())
}

func (e *Engine) rpcUploadCancel(s *sess, id string, params json.RawMessage) {
	entry, ok := e.finishEntry(s, id, params)
	if !ok {
		return
	}
	entry.mu.Lock()
	defer entry.mu.Unlock()
	if entry.state == uploadStateCommitted {
		e.replyErr(s, id, "conflict", "a finished upload cannot be cancelled")
		return
	}
	if entry.state == uploadStateUploading {
		entry.abortLocked(uploadStateCancelled)
	}
	e.reply(s, id, entry.result())
}
