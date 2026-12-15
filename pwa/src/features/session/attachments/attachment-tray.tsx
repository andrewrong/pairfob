import { X } from "lucide-react";
import { Button } from "../../../shared/ui/primitives/button";
import { attachT } from "./attach-copy";
import { attachmentTray, useTrayItems } from "./attachments-runtime";
import type { TrayItem } from "./attachments-tray";

function status(item: TrayItem): string {
  if (item.status === "failed") return item.error || attachT("failed");
  if (item.status === "preparing") return attachT("preparing");
  return `${item.percent}%`;
}

/** Small in-memory tray above the compose field: one row per image being uploaded. */
export function AttachmentTray({ compact = false }: { compact?: boolean }) {
  const items = useTrayItems();
  if (!items.length) return null;
  return <ul className={`attach-tray${compact ? " is-compact" : ""}`} aria-label={attachT("label")}>
    {items.map((item) => <li key={item.id} className={`attach-item is-${item.status}`}>
      <img className="attach-thumb" src={item.thumb} alt="" />
      <span className="attach-name">{item.name}</span>
      <span className={`attach-status${item.status === "failed" ? " is-error" : ""}`} role={item.status === "failed" ? "alert" : undefined}>
        {status(item)}
      </span>
      {item.status === "uploading" && <progress className="attach-bar" max={100} value={item.percent} />}
      {item.status === "failed" && <Button className="attach-act" onClick={() => attachmentTray.retry(item.id)}>{attachT("retry")}</Button>}
      <Button className="attach-act" aria-label={attachT("remove")} onClick={() => attachmentTray.remove(item.id)}>
        {compact ? <X size={14} aria-hidden="true" /> : attachT("remove")}
      </Button>
    </li>)}
  </ul>;
}
