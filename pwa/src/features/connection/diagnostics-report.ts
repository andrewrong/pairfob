/**
 * Hands the phone's unreported connection diagnostics to the computer, once per
 * established session. Best effort: a failed report is not retried and shows no
 * UI; the next session sends the same records again. Every attempt leaves a
 * diag_report record, so its outcome reaches the computer with a later report.
 */
import { connectionDiagnostics, recordConnectionDiagnostic } from "../../lib/protocol/connection-diagnostics";
import { ProtocolError } from "../../lib/protocol/errors";
import type { LiveSession } from "../../lib/protocol/session-types";

/**
 * Newest `at` the computer has acknowledged. It lives in the same scope as the
 * records (this page: sessionStorage, else memory), so that one page's report
 * never hides another page's unreported records.
 */
const MARKER_KEY = "pairfob.connection-diagnostics.reported.v1";
let remembered = 0;

/** Whether each watched session's current connection has had its report. */
const reported = new WeakMap<LiveSession, boolean>();

function marker(): number {
  try {
    return Math.max(remembered, Number(sessionStorage.getItem(MARKER_KEY)) || 0);
  } catch {
    return remembered;
  }
}

function advanceMarker(at: number): void {
  remembered = Math.max(at, marker());
  try {
    sessionStorage.setItem(MARKER_KEY, String(remembered));
  } catch { /* Memory lasts as long as the records it describes. */ }
}

/** A lost transport ends the connection; the next one reports again. */
function watch(session: LiveSession): void {
  if (reported.has(session)) return;
  reported.set(session, false);
  session.onEvent((event) => {
    if (event.type === "disconnected" || event.type === "reconnecting") reported.set(session, false);
  });
}

export async function reportDiagnostics(session: LiveSession, enabled: boolean): Promise<void> {
  if (!enabled || !session.reportConnectionDiagnostics) return;
  watch(session);
  if (reported.get(session)) return;
  reported.set(session, true);
  const after = marker();
  const records = connectionDiagnostics().filter((record) => record.at > after);
  if (!records.length) return;
  try {
    await session.reportConnectionDiagnostics(records);
  } catch (error) {
    recordConnectionDiagnostic({ event: "diag_report", code: error instanceof ProtocolError ? error.code : "other" });
    return;
  }
  recordConnectionDiagnostic({ event: "diag_report", code: "ok" });
  advanceMarker(Math.max(...records.map((record) => record.at)));
}
