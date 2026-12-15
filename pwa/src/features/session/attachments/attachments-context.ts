/** Which pane an upload belongs to, and whether the computer accepts uploads. */
import { currentDaemonId, liveSession } from "../../computers/catalog-store";
import { phase } from "../../connection/connection-store";
import { capabilityEnabled } from "../../operations/capabilities-store";
import { openPaneId } from "../session-store";

export type AttachmentScope = { daemonId: string | null; paneId: string };

export function currentAttachmentScope(): AttachmentScope | null {
  const paneId = openPaneId();
  if (phase() !== "live" || !paneId || !liveSession()) return null;
  return { daemonId: currentDaemonId(), paneId };
}

/** The attach button exists only with a live pane on a computer that accepts uploads. */
export function attachmentsAllowed(): boolean {
  return currentAttachmentScope() !== null && capabilityEnabled("upload_file");
}

export function scopeKey(): string | null {
  const scope = currentAttachmentScope();
  return scope ? `${scope.daemonId}/${scope.paneId}` : null;
}
