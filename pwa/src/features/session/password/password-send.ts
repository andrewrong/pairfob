import { t } from "../../../lib/i18n";
import { messageOf } from "../../../lib/notices";
import type { LiveSession } from "../../../lib/protocol/client";
import { liveSession } from "../../computers/catalog-store";
import { ProtocolError } from "../../../lib/protocol/errors";
import { sendComposedInput } from "../full-terminal/full-terminal";
import type { TerminalInputOutcome } from "../full-terminal/full-terminal-command";
import { isFullTerminal, openPaneId } from "../session-store";

/** The session and pane a password page was opened on. */
export type PasswordOwner = Readonly<{ session: LiveSession | null; paneId: string }>;

/** `uncertain`: the computer may have typed it, so it must never be sent again for the reader. */
export type PasswordResult = { kind: "sent" } | { kind: "failed"; message: string } | { kind: "uncertain" };

const UNCERTAIN_CODES = new Set(["unknown_outcome", "partial_failure", "bad_message"]);

/** Queued is not sent: the bridge writes Enter only after the computer accepted the text. */
async function writeToTerminal(text: string): Promise<PasswordResult> {
  const outcome = await new Promise<TerminalInputOutcome>((resolve, reject) => {
    if (!sendComposedInput(text, true, resolve)) reject(new ProtocolError("disconnected", "terminal is not open"));
  });
  if (outcome.kind === "refused") throw outcome.error;
  return { kind: outcome.kind === "written" ? "sent" : "uncertain" };
}

/**
 * One request carries the text and Enter. No echo is awaited, nothing is
 * retried, and the text is not written to any draft, preview or store.
 */
export async function sendPassword(owner: PasswordOwner, text: string): Promise<PasswordResult> {
  const { session, paneId } = owner;
  if (!session || liveSession() !== session || openPaneId() !== paneId) return { kind: "failed", message: "" };
  if (/[\r\n]/.test(text)) return { kind: "failed", message: t("pw.newline") };
  try {
    if (isFullTerminal()) return await writeToTerminal(text);
    await session.sendText(paneId, text, true);
    return { kind: "sent" };
  } catch (error) {
    if (!(error instanceof ProtocolError) || UNCERTAIN_CODES.has(error.code)) return { kind: "uncertain" };
    return { kind: "failed", message: messageOf(error) };
  }
}
