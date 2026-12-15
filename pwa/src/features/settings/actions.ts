export { selectNetworkMode } from "./network-preference";
import { currentScreen, goToScreen } from "../../app/navigation-store";
import { liveSession } from "../computers/catalog-store";
import { openPaneId } from "../session/session-store";
import { commitView } from "../../app/host";
import {
  applyDeviceList, beginSettingsRead, endSettingsRead, setDevicesError, settingsRequestIsCurrent,
} from "../connection/runtime-store";
import { t } from "../../lib/i18n";
import { bindSessionOwnerFromLive } from "../../features/session/bind-live";
import { applyComposeDraft, bumpViewIncarnation, parkComposeView } from "../session/drafts/compose-drafts";
import { isDesk } from "../../app/viewport";
import { refreshAgentQuota } from "../agent-quota/actions";
import { setSettingsSection, type SettingsSection } from "./settings-section";

/**
 * Settings controller — the feature's one connected adapter for settings reads
 * and transport preference. Request tokens come from the runtime domain so
 * a stale GetConfig/ListDevices answer cannot land on a replacement session.
 * After every publishing write, re-read the captured session/token before the
 * next mutation so a subscriber that switched computers cannot inherit the rest
 * of this read.
 */

export function settingsReadStillOwned(request: number, session: object | null): boolean {
  return session !== null && settingsRequestIsCurrent(request) && liveSession() === session;
}

export function sessionStillOwned(session: object | null): boolean {
  return session !== null && liveSession() === session;
}

/** Open Settings on one of its pages (the overview unless asked otherwise). */
export function openSettingsSection(section: SettingsSection): void {
  setSettingsSection(section);
  if (currentScreen() !== "settings") openSettings();
}

export function openSettings(): void {
  // Leaving the open pane parks its guided draft first: leaveSettings reapplies
  // the parked text on return, so an entry that skips the park would come back
  // to an empty field.
  if (currentScreen() === "pane") parkComposeView();
  goToScreen("settings");
  commitView();
  void refreshSettings();
}

/**
 * Leave settings. Returning to the open pane keeps the session-owned draft
 * ceremony the other adopt-screen callers use: invalidate the view incarnation,
 * rebind the live owner and reapply the parked draft. The navigation commits
 * through the application port so the arriving screen is composed synchronously.
 */
export function leaveSettings(): void {
  setSettingsSection("overview");
  if (isDesk() && openPaneId()) {
    bumpViewIncarnation();
    goToScreen("pane");
    bindSessionOwnerFromLive();
    applyComposeDraft();
  } else {
    goToScreen("home");
  }
  commitView();
}

export async function refreshSettings(): Promise<void> {
  void refreshAgentQuota();
  const session = liveSession();
  const request = beginSettingsRead();
  if (!session || !settingsReadStillOwned(request, session)) {
    endSettingsRead(request);
    return;
  }
  const devices = await Promise.allSettled([session.listDevices()]).then(([result]) => result);
  if (!settingsReadStillOwned(request, session)) return;
  if (devices.status === "fulfilled") {
    applyDeviceList(Array.isArray(devices.value.devices) ? devices.value.devices : [], "");
  } else {
    setDevicesError(t("err.devicesLoad"));
  }
  if (!settingsReadStillOwned(request, session)) return;
  endSettingsRead(request);
}
