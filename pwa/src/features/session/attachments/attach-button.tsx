import { Paperclip } from "lucide-react";
import { useRef, useSyncExternalStore } from "react";
import { Button } from "../../../shared/ui/primitives/button";
import { computersStore } from "../../computers/catalog-store";
import { connectionStore } from "../../connection/connection-store";
import { capabilitiesStore } from "../../operations/capabilities-store";
import { sessionStore } from "../session-store";
import { haptic } from "../../../lib/dom";
import { attachT } from "./attach-copy";
import { attachmentsAllowed } from "./attachments-context";
import { attachmentTray } from "./attachments-runtime";

export type AttachButtonProps = {
  /** Labeled row variant for surfaces without a compose field (full-terminal live mode). */
  labeled?: boolean;
};

function subscribeAllowed(listener: () => void): () => void {
  const stops = [sessionStore, computersStore, connectionStore, capabilitiesStore].map((store) => store.subscribe(listener));
  return () => stops.forEach((stop) => stop());
}

/**
 * The one attach affordance, mounted in every compose mode. It opens the
 * system picker for images (up to 4); hidden unless the pane is live and the
 * computer accepts uploads.
 */
export function AttachButton({ labeled = false }: AttachButtonProps) {
  const input = useRef<HTMLInputElement>(null);
  const allowed = useSyncExternalStore(subscribeAllowed, attachmentsAllowed);
  if (!allowed) return null;
  return <>
    <Button
      type="button"
      className={labeled ? "attach-btn attach-btn-labeled" : "attach-btn"}
      aria-label={attachT("pick")}
      onClick={() => {
        haptic(2);
        input.current?.click();
      }}
    >
      <Paperclip className="attach-glyph" size={20} aria-hidden="true" />
      {labeled && <span className="attach-btn-text">{attachT("pick")}</span>}
    </Button>
    <input ref={input} type="file" accept="image/*" multiple tabIndex={-1} aria-hidden="true" className="attach-native-input"
      onChange={(event) => {
        const target = event.currentTarget;
        const files = target.files ? Array.from(target.files) : [];
        // Clearing lets the same image be picked again.
        target.value = "";
        if (files.length) attachmentTray.add(files);
      }} />
  </>;
}
