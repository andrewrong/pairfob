/**
 * The phone's real connection path against an in-memory computer: page load,
 * ReconnectingSession, GetConfig observation and the report it triggers, then a
 * lost socket and the automatic reconnect. Only the clock, the page state and
 * the socket peer are stand-ins.
 *
 * It replaces process-wide globals: import it only from an isolated test file.
 */
import { spyOn } from "bun:test";
import "./boot-dom";
import { SessionSocket, socketPair, type RPCReply } from "./session-socket-fixture";
import { refreshHerdConfig } from "../src/features/connection/runtime";
import { recordConnectionDiagnostic, recordPageLoad, type ConnectionDiagnostic } from "../src/lib/protocol/connection-diagnostics";
import { sessionOverWS } from "../src/lib/protocol/session-ws";

const IPHONE_CHROME = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) CriOS/130.0 Mobile/15E148 Safari/604.1";

function config(): Record<string, unknown> {
  const capabilities: Record<string, boolean> = { connection_diagnostics: true };
  for (const key of [
    "create_conversation", "create_tab", "split_pane", "prompt_agent", "history",
    "list_worktrees", "create_worktree", "open_worktree", "resize_pane", "swap_pane", "zoom_pane",
  ]) capabilities[key] = false;
  return {
    protocol: 1, build: "v1.0.0", daemon_id: socketPair.daemonId, hostname: "herdbox", runtime: "herdr",
    vapid_public: "", submit_keys: ["Enter"], idle_pause_ms: 5000, push_delivery: "webpush", push_enabled: false,
    capabilities, agent_kinds: [],
  };
}

/** Yield to the event loop until the condition holds. */
async function until(condition: () => boolean): Promise<void> {
  for (let turn = 0; turn < 1_000; turn++) {
    if (condition()) return;
    await new Promise((resolve) => setTimeout(resolve, 0));
  }
  throw new Error("the phone never got there");
}

export type Report = { records: ConnectionDiagnostic[] };

/**
 * Run one page: connect, lose the socket, reconnect. `answer` is the computer's
 * reply to the n-th report. Returns the params of every report on the wire.
 */
export async function runPhone(answer: (nth: number) => RPCReply): Promise<Report[]> {
  let now = Date.now();
  const clock = spyOn(Date, "now").mockImplementation(() => ++now);
  Object.defineProperty(document, "visibilityState", { value: "visible", configurable: true });
  Object.defineProperty(navigator, "userAgent", { value: IPHONE_CHROME, configurable: true });
  Object.defineProperty(globalThis, "WebSocket", { configurable: true, writable: true, value: SessionSocket });
  const reports: Report[] = [];
  SessionSocket.respond = (request) => {
    if (request.op === "GetConfig") return { ok: true, result: config() };
    if (request.op !== "ReportConnectionDiagnostics") return null;
    reports.push(request.params as Report);
    return answer(reports.length);
  };

  recordPageLoad();
  const session = await sessionOverWS("wss://pairfob.test/v2/ws", socketPair);
  const observe = () => refreshHerdConfig({
    saveCredential: async () => undefined,
    reloadComputers: async () => undefined,
    refreshFromSession: async () => undefined,
    commitView: () => undefined,
    currentLive: () => session,
    currentCredential: () => null,
  });
  let reconnected = false;
  session.onEvent((event) => {
    if (event.type !== "connected") return;
    reconnected = true;
    recordConnectionDiagnostic({ event: "view_committed" });
  });
  await observe();
  await until(() => reports.length === 1);
  // The reply is handled on a later turn than the request is received.
  for (let turn = 0; turn < 20; turn++) await new Promise((resolve) => setTimeout(resolve, 0));

  SessionSocket.instances.at(-1)!.finishClose();
  await until(() => reconnected);
  await observe();
  await until(() => reports.length === 2);
  for (let turn = 0; turn < 20; turn++) await new Promise((resolve) => setTimeout(resolve, 0));

  session.close();
  clock.mockRestore();
  return reports;
}
