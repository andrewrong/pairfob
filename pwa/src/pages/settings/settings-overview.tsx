import { LanguageControl } from "../../features/settings/language";
import { setSettingsSection } from "../../features/settings/settings-section";
import { t } from "../../lib/i18n";
import type { TermMode } from "../../lib/terminal-mode";
import { SetGroup, SetItem } from "../../shared/ui/primitives";
import { ComputerPanel, type LinkState } from "./computer-panel";
import { SessionDefaults, TextSizeControl } from "./settings-defaults";

export type SettingsOverviewInput = {
  computerName: string;
  link: LinkState;
  defaultTermMode: TermMode;
  defaultComposeLive: boolean;
  composeEnterSends: boolean;
  /** The desktop names the local group for the device, not the phone. */
  desk: boolean;
};

/**
 * The Settings overview: the computer panel (tap for the computer page), the session defaults chosen in place, then this device's
 * language. Nothing here opens a sheet; explanations sit in
 * the notes under each card.
 */
export function SettingsOverview({ input }: { input: SettingsOverviewInput }) {
  return (
    <>
      <ComputerPanel name={input.computerName} link={input.link} onOpen={() => setSettingsSection("connection")} />
      <SessionDefaults mode={input.defaultTermMode} live={input.defaultComposeLive} enterSends={input.composeEnterSends} />
      <SetGroup label={t(input.desk ? "set.deviceSection" : "settings.phoneSection")}>
        <SetItem className="language-item" label={t("settings.language")} trailing={<LanguageControl className="set-seg" />} />
        <SetItem className="text-size-item" label={t("set.textSize")} trailing={<TextSizeControl />} />
      </SetGroup>
    </>
  );
}
