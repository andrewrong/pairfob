/**
 * Session readiness for attachments. Uploads run as soon as the session is
 * established; the tray's auto-start reacts to this readiness.
 */
import { useSyncExternalStore } from "react";
import { connectionStore } from "../../connection/connection-store";
import { computersStore, liveSession } from "../../computers/catalog-store";
import { capabilitiesStore } from "../../operations/capabilities-store";
import { attachmentSessionReady } from "./attachments-context";

export function subscribeAttachmentSession(listener: () => void): () => void {
  const subscriptions = [connectionStore.subscribe(listener), computersStore.subscribe(listener),
    capabilitiesStore.subscribe(listener), liveSession()?.onEvent?.(listener)];
  return () => subscriptions.forEach(unsubscribe => unsubscribe?.());
}

export function useAttachmentSessionReady(): boolean {
  return useSyncExternalStore(subscribeAttachmentSession, attachmentSessionReady);
}
