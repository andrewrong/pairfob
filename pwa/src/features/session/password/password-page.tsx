import { Eye, EyeOff, SquareTerminal } from "lucide-react";
import { useEffect, useRef, useState, useSyncExternalStore, type ClipboardEvent, type KeyboardEvent } from "react";
import { parseAnsi } from "../../../lib/ansi";
import { agentTitle, type DashboardAgentCard as AgentCard } from "../../../lib/dashboard";
import { t } from "../../../lib/i18n";
import type { ActionSheetController } from "../../../shared/ui/overlay/action-sheet";
import { Button, Spinner } from "../../../shared/ui/primitives";
import { captureNoticeScope } from "../../../app/notices-store";
import type { NoticeScope } from "../../../lib/notice-scope";
import { liveSession } from "../../computers/catalog-store";
import { usePreferences } from "../../settings/hooks";
import { fullTerminalScreenText } from "../full-terminal/full-terminal";
import { subscribeFullTerminalScreen } from "../full-terminal/full-terminal-view";
import { PanePage } from "../guided/pane-page";
import { useSession } from "../hooks";
import { isFullTerminal, livePaneText } from "../session-store";
import { announceWhenBack, watchPasswordOwner } from "./password-owner";
import { sendPassword } from "./password-send";

/** The last non-blank row on screen: a hint at what is asking, never a gate. */
function useLastScreenLine(paneId: string): string {
  useSession();
  const full = isFullTerminal();
  const terminalText = useSyncExternalStore(subscribeFullTerminalScreen, () => full ? fullTerminalScreenText(paneId) : "");
  const lines = full ? terminalText.split("\n") : parseAnsi(livePaneText()).map((line) => line.text);
  return [...lines].reverse().find((line) => line.trim())?.trim() ?? "";
}

type Stage = "idle" | "sending" | "uncertain";

/**
 * Masked entry for a prompt that does not echo. The text lives only in the
 * field: the input is uncontrolled so React never copies it into state or into
 * the `value` attribute.
 */
export function PasswordPage({ modal, agent }: { modal: ActionSheetController; agent: AgentCard }) {
  const { listGroup } = usePreferences();
  const lastLine = useLastScreenLine(agent.paneId);
  const input = useRef<HTMLInputElement>(null);
  const [filled, setFilled] = useState(false);
  const [shown, setShown] = useState(false);
  const [stage, setStage] = useState<Stage>("idle");
  const [error, setError] = useState("");
  const [owner] = useState(() => ({ session: liveSession(), paneId: agent.paneId }));
  /** The send in flight or left in doubt, with the scope its notice belongs to. */
  const attempt = useRef<{ scope: NoticeScope; uncertain: boolean } | null>(null);
  /** False once the page is closed or its pane is gone: a late result may not touch it. */
  const open = useRef(true);
  const sending = stage === "sending";
  const uncertain = stage === "uncertain";

  useEffect(() => {
    const field = input.current;
    open.current = true;
    const drop = () => {
      open.current = false;
      if (field) field.value = "";
    };
    const stop = watchPasswordOwner(owner, () => {
      drop();
      // Closing the page must not take the warning with it.
      if (attempt.current?.uncertain) announceWhenBack(owner, t("pw.uncertain"), attempt.current.scope);
      modal.dismiss();
    });
    return () => {
      stop();
      drop();
    };
  }, [modal, owner]);

  const submit = async () => {
    const field = input.current;
    if (!field?.value || attempt.current) return;
    const text = field.value;
    field.value = "";
    const current = { scope: captureNoticeScope(), uncertain: false };
    attempt.current = current;
    setFilled(false);
    setShown(false);
    setError("");
    setStage("sending");
    const result = await sendPassword(owner, text);
    if (!open.current) {
      if (result.kind !== "sent") {
        announceWhenBack(owner, result.kind === "failed" ? result.message : t("pw.uncertain"), current.scope);
      }
      return;
    }
    if (result.kind === "sent") {
      modal.dismiss();
      return;
    }
    if (result.kind === "uncertain") {
      current.uncertain = true;
      setStage("uncertain");
      return;
    }
    attempt.current = null;
    setStage("idle");
    setError(result.message);
  };
  const onKeyDown = (event: KeyboardEvent) => {
    if (event.key !== "Enter" || event.nativeEvent.isComposing) return;
    event.preventDefault();
    void submit();
  };
  // A single-line field would silently join the lines and send something else.
  const onPaste = (event: ClipboardEvent) => {
    if (!/[\r\n]/.test(event.clipboardData.getData("text"))) return;
    event.preventDefault();
    setError(t("pw.newline"));
  };

  return <PanePage>
    <div className="create-sheet-body pane-create password-page">
      <h3 className="create-label">{t("pw.to")}</h3>
      <div className="pane-where">
        <SquareTerminal size={18} aria-hidden="true" />
        <span className="pane-where-text"><b>{agentTitle(agent, listGroup)}</b>
          <code aria-label={t("pw.lastLine")}>{lastLine}</code></span>
      </div>
      <label className={`create-field${sending ? " is-busy" : ""}`}>
        <span>{t("pw.field")}</span>
        <span className="pane-rename">
          <input ref={input} className="create-input" type={shown ? "text" : "password"} aria-label={t("pw.field")}
            autoComplete="off" autoCorrect="off" autoCapitalize="off" spellCheck={false} enterKeyHint="send"
            readOnly={sending} disabled={uncertain} onKeyDown={onKeyDown} onPaste={onPaste}
            onInput={(event) => { setFilled(event.currentTarget.value !== ""); setError(""); }} />
          {!uncertain && <Button className="icon-btn pane-rename-clear password-eye" aria-label={t(shown ? "pw.hide" : "pw.show")}
            disabled={sending} onPointerDown={(event) => event.preventDefault()} onClick={() => setShown((value) => !value)}>
            {shown ? <EyeOff size={20} aria-hidden="true" /> : <Eye size={20} aria-hidden="true" />}
          </Button>}
        </span>
      </label>
      <div className="create-footer pane-page-footer">
        {uncertain ? <>
          <p className="password-uncertain" role="alert">{t("pw.uncertain")}</p>
          <Button className="btn" onClick={modal.dismiss}>{t("close")}</Button>
        </> : <>
          {error ? <p className="pane-page-note is-error" role="alert">{error}</p>
            : <p className="pane-page-note">{t("pw.note")}</p>}
          <div className="password-actions">
            <Button className="btn" disabled={sending} onClick={modal.dismiss}>{t("cancel")}</Button>
            <Button className="btn btn-primary" disabled={!filled || sending} aria-busy={sending}
              onPointerDown={(event) => event.preventDefault()} onClick={() => void submit()}>
              {sending ? <><Spinner />{t("pw.sending")}</> : t("pw.send")}
            </Button>
          </div>
        </>}
      </div>
    </div>
  </PanePage>;
}
