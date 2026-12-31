import { MoreHorizontal } from "lucide-react";
import { computerTitle } from "../../lib/computer-catalog";
import { t } from "../../lib/i18n";
import { retryComputer } from "../../features/computers/actions";
import { Button, StatusDot } from "../../shared/ui/primitives";
import { openComputerSheet, sheetComputer } from "./computer-sheet";

/**
 * Another page of this phone took the computer over. The page stays paused until
 * the reader asks for it back, or leaves it and returns: redialing on a timer
 * would take the computer from the page in use.
 */
export function KickedShell({ retrying }: { retrying: boolean }) {
  const pair = sheetComputer();
  const name = pair ? computerTitle(pair) : t("boot.computer");
  const line = t("kicked.title");
  return (
    <div className="page herd-page kicked-shell">
      <header className="herd-head">
        <div className="herd-head-row">
          <Button className="host-title is-warn" aria-haspopup="dialog" aria-label={t("host.aria", { host: name, status: line })}
            onClick={() => openComputerSheet(name, line)}>
            <StatusDot tone="warn" />
            <span className="host-title-text">
              <span className="host-title-name">{name}<MoreHorizontal size={16} aria-hidden="true" /></span>
              <span className="host-title-line">{line}</span>
            </span>
          </Button>
        </div>
      </header>
      <section className="kicked-main">
        <h1>{t("kicked.title")}</h1>
        <p>{t("kicked.body")}</p>
        <Button className="btn btn-primary conn-retry" disabled={retrying} onClick={retryComputer}>
          {retrying ? t("kicked.connecting") : t("kicked.continue")}
        </Button>
      </section>
    </div>
  );
}
