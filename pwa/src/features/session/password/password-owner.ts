import { currentScreen, navigationStore } from "../../../app/navigation-store";
import { showError } from "../../../app/notices-store";
import type { NoticeScope } from "../../../lib/notice-scope";
import { pageHidden, watchPageVisibility } from "../../../lib/protocol/page-activity";
import { computersStore, liveSession } from "../../computers/catalog-store";
import { connectionStore } from "../../connection/connection-store";
import { openPaneId, sessionStore } from "../session-store";
import type { PasswordOwner } from "./password-send";

const LOST_EVENTS = new Set(["disconnected", "reconnecting", "terminal"]);

/** Calls `onGone` when the reader can no longer be typing at the owner's prompt. */
export function watchPasswordOwner({ session, paneId }: PasswordOwner, onGone: () => void): () => void {
  let stops: Array<() => void> = [];
  const stop = () => {
    for (const release of stops.splice(0)) release();
  };
  const leave = () => {
    if (!stops.length) return;
    stop();
    onGone();
  };
  const check = () => {
    if (liveSession() !== session || openPaneId() !== paneId || currentScreen() !== "pane"
      || !connectionStore.get().networkOnline || pageHidden()) leave();
  };
  stops = [sessionStore, computersStore, connectionStore, navigationStore].map((store) => store.subscribe(check));
  stops.push(watchPageVisibility(check));
  if (session) stops.push(session.onEvent((event) => { if (LOST_EVENTS.has(event.type)) leave(); }));
  // The pane may already have changed between opening the menu and this page.
  queueMicrotask(() => { if (stops.length) check(); });
  return stop;
}

/**
 * Raise a notice once the reader can see it. Reconnecting and returning to the
 * page both clear the toast, so wait for them to finish. The scope keeps it on
 * the pane the text was sent to.
 */
export function announceWhenBack({ session }: PasswordOwner, text: string, scope: NoticeScope): void {
  const ready = () => !pageHidden() && (liveSession() !== session || session?.isConnected() === true);
  if (ready()) {
    showError(text, scope, true);
    return;
  }
  const stops: Array<() => void> = [];
  const attempt = () => queueMicrotask(() => {
    if (!stops.length || !ready()) return;
    for (const release of stops.splice(0)) release();
    showError(text, scope, true);
  });
  stops.push(watchPageVisibility(attempt), computersStore.subscribe(attempt));
  if (session) stops.push(session.onEvent((event) => { if (event.type === "connected") attempt(); }));
}
