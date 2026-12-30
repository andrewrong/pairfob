import { afterEach, expect, test } from "bun:test";
import { act } from "react";
import {
  field, flush, openPasswordPage, press, settle, setupGuidedPane, sheetOpen, teardownPane, typePassword,
} from "../../../../test-support/password-sheet";
import { SessionSocket, socketPair, type RPCRequest } from "../../../../test-support/session-socket-fixture";
import { resetBoardTestDOM } from "../../../../test-support/dom";
import { sessionOverWS } from "../../../lib/protocol/session-ws";
import type { LiveSession } from "../../../lib/protocol/client";

const realSocket = globalThis.WebSocket;
let session: LiveSession | null = null;

afterEach(async () => {
  await teardownPane();
  session?.close();
  session = null;
  for (const socket of SessionSocket.instances) socket.finishClose();
  SessionSocket.respond = null;
  Object.defineProperty(globalThis, "WebSocket", { configurable: true, writable: true, value: realSocket });
});

// covers: A1
test("Send puts exactly one SendText with submit on the wire and waits for no echo", async () => {
  // A visible page first: a session opened on a hidden one only reports "checking".
  await resetBoardTestDOM();
  const requests: RPCRequest[] = [];
  SessionSocket.instances = [];
  SessionSocket.hold = "none";
  SessionSocket.respond = (request) => {
    if (request.op === "Ping") return null;
    requests.push(request);
    return { ok: true, result: { ok: true, operation_id: request.params.operation_id } };
  };
  Object.defineProperty(globalThis, "WebSocket", { configurable: true, writable: true, value: SessionSocket });
  session = await sessionOverWS("wss://pairfob.test/v2/ws", socketPair);
  await setupGuidedPane(session);
  await act(settle);

  openPasswordPage();
  // Leading, trailing and inner spaces and non-ASCII characters all belong to it.
  typePassword("  invented demo é密 ");
  await press("发送");
  await flush();

  const sends = requests.filter((request) => request.op === "SendText");
  expect(sends.map((request) => [request.params.pane_id, request.params.text, request.params.submit]))
    .toEqual([["p1", "  invented demo é密 ", true]]);
  // No guarded Enter and no screen comparison before it.
  expect(requests.filter((request) => request.op === "SendKeys")).toEqual([]);
  expect(sheetOpen()).toBeFalse();
  expect(field()).toBeNull();
});
