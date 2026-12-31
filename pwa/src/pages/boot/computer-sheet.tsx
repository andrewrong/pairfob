import { RefreshCw, Trash2 } from "lucide-react";
import { t } from "../../lib/i18n";
import { forgetComputer, retryComputer } from "../../features/computers/actions";
import { computers, credential } from "../../features/computers/catalog-store";
import { MenuChoice, showActionSheet } from "../../shared/ui/overlay";

/** The single paired computer; the failure pages only exist when there is exactly one. */
export function sheetComputer() {
  return credential() ?? computers()[0] ?? null;
}

/** The "computer" menu behind the header title of a page with no connection. */
export function openComputerSheet(name: string, line: string): void {
  const pair = sheetComputer();
  showActionSheet(t("host.sheetTitle"), (modal) => (
    <>
      <MenuChoice modal={modal} icon={<RefreshCw size={18} aria-hidden="true" />} title={t("host.retry")} action={retryComputer} />
      {pair ? (
        <MenuChoice modal={modal} danger icon={<Trash2 size={18} aria-hidden="true" />} title={t("unreach.forget")}
          action={() => void forgetComputer(pair.daemonId)} />
      ) : null}
    </>
  ), { subtitle: `${name} · ${line}` });
}
