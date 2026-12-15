# Workspace upload (V2)

The phone sends a screenshot, or a voice recording for `TranscribeAudio`, to
the computer with five inner RPCs on an Established Pairfob session:
`WorkspaceUploadBeginV2`, `WorkspaceUploadWriteV2`, `WorkspaceUploadStatusV2`,
`WorkspaceUploadCommitV2` and `WorkspaceUploadCancelV2`. The legacy
`WorkspaceUpload{Begin,Write,Status,Commit,Cancel}` ops are gone: an old page
that calls them gets `unknown_op`. The capability key `upload_file` is kept
with the same value as `upload_file_v2`.

## Request shapes

- Begin: `pane_id`, `upload_id`, `operation_id`, `name`, `size`, `sha256`,
  `mime` (optional `session` on every op).
- Write: `pane_id`, `upload_id`, `operation_id`, `offset`, `data_b64`.
- Status: `pane_id`, `upload_id`.
- Commit / Cancel: `pane_id`, `upload_id`, `operation_id`.

`operation_id` is accepted and validated but not used for replay: there are no
receipts. A client that lost a reply asks `Status`.

## Accepted files

- `mime` must be `image/jpeg`, `image/png`, `image/webp`, or a recording type:
  `audio/mp4`, `audio/x-m4a`, `audio/webm`, `audio/ogg`, `audio/mpeg`,
  `audio/wav`. Anything else is `invalid_argument` at Begin.
- At most 20 MiB per file (`too_large` at Begin).
- The pane must resolve to a live root that is under the active Herdr roots or
  `PAIRFOB_ALLOWED_ROOTS` (`forbidden` / `workspace_not_found` otherwise).

## Sequential writes

An upload keeps its state (`uploading`, `committed`, `cancelled`), the bytes
received, the declared SHA-256 and a staged file. Chunks are at most 131072
decoded bytes and must arrive one at a time. `WriteV2` requires `offset` to
equal the bytes already received; any other offset (a repeated chunk or a gap)
is `conflict` and nothing is written. A write that would pass the declared size
is `invalid_argument`. A zero-byte file uses Begin + Commit only.

`StatusV2` reports only the state and `offset` (bytes received). A repeated
Begin with identical fields before any byte arrived returns the same state;
a repeated Commit of a committed upload returns the committed state.

## Commit and storage

Commit requires `offset == size` (`conflict` otherwise) and verifies SHA-256.
On a mismatch the upload becomes `cancelled`, its staged file is deleted and the
reply is `invalid_argument`. On success the daemon renames the staged file to
`<AttachBase>/<new uuid>/attachment.<ext>` where `AttachBase` is
`os.TempDir()/pairfob-attachments/<first 16 hex of sha256(canonical root)>`.
The client file name is display data and never part of a path. Cancel deletes
the staged file; a committed upload cannot be cancelled (`conflict`).
Unfinished uploads are dropped after 24 hours; committed entries stay in
memory for one hour (so `TranscribeAudio` can find them) and the file stays.

## Responses

Every op replies with the `workspaceUploadStateV2` object: `upload_id`,
`state`, `offset`, `size`, `sha256`, `chunk_bytes` (always 131072), and on a
committed upload also `path` (absolute), `relative_path` (`<uuid>/attachment.<ext>`),
`name` and `mime`.
