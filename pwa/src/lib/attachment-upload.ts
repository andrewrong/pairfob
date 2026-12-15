// Upload one image through WorkspaceUpload{Begin,Write,Commit}V2: one chunk in
// flight at a time, no resume. A failure leaves the half-written upload for
// the computer to expire; the caller retries by calling this again.
import { ProtocolError } from "./protocol/errors.ts";
import { ATTACHMENT_UPLOAD_CHUNK_BYTES_V2, type UploadState } from "./protocol/attachments.ts";
import type { LiveSession } from "./protocol/session-types.ts";
import { newUUID } from "./ids";

export const UPLOAD_MAX_BYTES = 20 * 1024 * 1024;

export type UploadOptions = {
  signal?: AbortSignal;
  onProgress?: (sent: number, total: number) => void;
};

export type CommittedUpload = Extract<UploadState, { state: "committed" }>;

function aborted(signal?: AbortSignal): void {
  if (signal?.aborted) throw new DOMException("上传已取消", "AbortError");
}

async function sha256Hex(bytes: ArrayBuffer): Promise<string> {
  const digest = new Uint8Array(await crypto.subtle.digest("SHA-256", bytes));
  return Array.from(digest, (b) => b.toString(16).padStart(2, "0")).join("");
}

function base64(bytes: Uint8Array): string {
  let binary = "";
  for (let i = 0; i < bytes.length; i += 0x8000) {
    binary += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  }
  return btoa(binary);
}

export async function uploadFile(
  session: LiveSession,
  paneId: string,
  file: File,
  options: UploadOptions = {},
): Promise<CommittedUpload> {
  const begin = session.workspaceUploadBeginV2;
  const write = session.workspaceUploadWriteV2;
  const commit = session.workspaceUploadCommitV2;
  if (session.supportsUploadV2?.() !== true || !begin || !write || !commit) {
    throw new ProtocolError("forbidden", "电脑端版本不支持附件，请确认电脑在线并更新到最新版本");
  }
  if (file.size > UPLOAD_MAX_BYTES) throw new ProtocolError("too_large", "图片不能超过 20 MiB");
  aborted(options.signal);

  const bytes = new Uint8Array(await file.arrayBuffer());
  const sha256 = await sha256Hex(bytes.buffer as ArrayBuffer);
  aborted(options.signal);

  const uploadId = newUUID();
  const mime = file.type || "application/octet-stream";
  await begin.call(session, { pane_id: paneId, upload_id: uploadId, name: file.name, size: bytes.length, sha256, mime });
  options.onProgress?.(0, bytes.length);

  for (let offset = 0; offset < bytes.length;) {
    aborted(options.signal);
    const end = Math.min(offset + ATTACHMENT_UPLOAD_CHUNK_BYTES_V2, bytes.length);
    const state = await write.call(session, {
      pane_id: paneId,
      upload_id: uploadId,
      offset,
      data_b64: base64(bytes.subarray(offset, end)),
    });
    if (state.state !== "uploading" || state.offset !== end) {
      throw new ProtocolError("conflict", "电脑端确认的上传进度与发送的不一致");
    }
    offset = end;
    options.onProgress?.(offset, bytes.length);
  }

  aborted(options.signal);
  const done = await commit.call(session, paneId, uploadId);
  if (done.state !== "committed") throw new ProtocolError("conflict", "电脑端未确认提交");
  return done;
}
