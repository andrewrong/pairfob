import { RefreshCw, SlidersHorizontal } from "lucide-react";
import { reconnectLiveSessions } from "../../features/connection/controller";
import { openSettingsSection } from "../../features/settings/actions";
import { t } from "../../lib/i18n";
import { MenuChoice, showActionSheet } from "../../shared/ui/overlay";
import type { HerdHostView } from "../../features/dashboard/model/herd-view";

/**
 * The computer panel behind the phone header title. It replaces the old top
 * bar's Computers link and status line: which computer, how it is reached, a
 * retry while contact is lost, switching, connection details and adding one.
 */
export function openHostMenu(host: HerdHostView): void {
  showActionSheet(t("host.sheetTitle"), (modal) => (
    <>
      {host.tone !== "live" && host.tone !== "demo" ? (
        <MenuChoice modal={modal} icon={<RefreshCw size={18} aria-hidden="true" />} title={t("host.retry")}
          action={() => reconnectLiveSessions("probe")} />
      ) : null}
      <MenuChoice modal={modal} icon={<SlidersHorizontal size={18} aria-hidden="true" />} title={t("host.details")}
        action={() => openSettingsSection("connection")} />
    </>
  ), { subtitle: host.line });
}
