/** The page's one tray, wired to the live session, the compose field and the browser. */
import { useSyncExternalStore } from "react";
import { compressImage } from "../../../lib/attachment-compress";
import { uploadFile } from "../../../lib/attachment-upload";
import { ProtocolError } from "../../../lib/protocol/errors";
import { liveSession } from "../../computers/catalog-store";
import { insertAtCaret } from "../voice/voice-insert";
import { currentAttachmentScope, scopeKey } from "./attachments-context";
import { createTray, type TrayItem } from "./attachments-tray";

export const attachmentTray = createTray({
  compress: compressImage,
  async upload(file, onProgress) {
    const scope = currentAttachmentScope();
    const session = liveSession();
    if (!scope || !session) throw new ProtocolError("disconnected", "连接已断开");
    return (await uploadFile(session, scope.paneId, file, { onProgress })).path;
  },
  insert: (path) => insertAtCaret(path),
  scopeKey,
  thumbnail: (file) => URL.createObjectURL(file),
  revoke: (url) => URL.revokeObjectURL(url),
});

export function useTrayItems(): readonly TrayItem[] {
  return useSyncExternalStore(attachmentTray.subscribe, attachmentTray.items, attachmentTray.items);
}

/** The IndexedDB journal of earlier versions is no longer read; drop it once at startup. */
export function deleteLegacyAttachmentJournal(): void {
  try {
    indexedDB?.deleteDatabase("pairfob-attachments-v1");
  } catch {
    /* storage unavailable */
  }
}
