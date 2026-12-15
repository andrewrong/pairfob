import { t } from "../../lib/i18n";

/**
 * Pure copy for the settings connection card. The caller supplies the live
 * round trip; this file does not read application state.
 */

export type SettingsNetworkInput = {
  relayRttMs: number | null;
};

export function settingsNetworkPath(input: SettingsNetworkInput): string {
  return input.relayRttMs === null ? t("settings.networkTailnetPending") : t("settings.networkTailnet", { ms: input.relayRttMs });
}
