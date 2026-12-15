import { Download } from "lucide-react";
import type { RuntimeRecord } from "../../features/connection/runtime-store";
import { revokeSelf } from "../../features/operations/controller";
import { exportConnectionDiagnostics } from "../../features/settings/connection-diagnostics";
import { t } from "../../lib/i18n";
import type { DomainView } from "../../shared/model/domain-store";
import { Button, SetAction, SetGroup, SetItem } from "../../shared/ui/primitives";
import { ComputerPanel, type LinkState } from "./computer-panel";
import { DevicesGroup } from "./settings-devices";

/**
 * The computer page behind the overview's panel: the same panel, the network
 * route, the computer's version and update, its paired devices, diagnostics,
 * and unpairing this phone from it — everything that belongs to this computer.
 */

function RouteGroup() {
  return <SetGroup className="route-group" label={t("set.routeGroup")}>
    <SetItem label={t("settings.networkTailnetLabel")} sub={t("settings.networkTailnetNote")} />
  </SetGroup>;
}

export function ComputerSection({ name, link, runtime, connected }: {
  name: string; link: LinkState; runtime: DomainView<RuntimeRecord>; connected: boolean;
}) {
  return <>
    <ComputerPanel name={name} link={link} />
    <RouteGroup />
    <DevicesGroup runtime={runtime} connected={connected} />
    <SetGroup label={t("set.diagGroup")}>
      <SetItem label={t("settings.exportConnectionDiagnostics")} sub={t("settings.connectionDiagnosticsLocal")}
        trailing={<SetAction onClick={exportConnectionDiagnostics}><Download size={14} aria-hidden="true" />{t("set.export")}</SetAction>} />
    </SetGroup>
    <SetGroup note={t("settings.unpairNote")}>
      <Button className="set-item set-danger" onClick={() => void revokeSelf()}>{t("settings.unpair")}</Button>
    </SetGroup>
  </>;
}
