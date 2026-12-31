/**
 * One phone page: the real application over an in-memory computer and credential
 * store, with a fake clock and a page visibility the test controls. It replaces
 * process-wide globals until `closePage` restores them.
 */
import { resetBoardTestDOM, happy } from "./dom";
import { jest } from "bun:test";
import { act } from "react";
import { SessionSocket, socketPair, type HoldStage } from "./session-socket-fixture";
import { encodeCredential } from "../src/lib/credentials";

const realSetTimeout = globalThis.setTimeout;
const TIMERS = ["setTimeout", "clearTimeout", "setInterval", "clearInterval"] as const;
let restore: Array<() => void> = [];
let app: typeof import("../src/app/bootstrap") | null = null;

function replace(target: object, key: string, value: unknown): void {
  const before = Object.getOwnPropertyDescriptor(target, key);
  Object.defineProperty(target, key, { configurable: true, writable: true, value });
  restore.push(() => {
    if (before) Object.defineProperty(target, key, before);
    else delete (target as Record<string, unknown>)[key];
  });
}

/** Just enough IndexedDB for the credential catalog. */
function memoryIndexedDB() {
  const stores: Record<string, Map<string, unknown>> = {
    credentials: new Map([[socketPair.daemonId, encodeCredential({
      ...socketPair, endpointOrigin: location.origin, label: "iPhone", createdAt: 1, hostname: "demo-mac",
    })]]),
    settings: new Map(),
  };
  const request = (result: unknown) => {
    const req = { result, onsuccess: null as null | (() => void) };
    queueMicrotask(() => req.onsuccess?.());
    return req;
  };
  const db = {
    objectStoreNames: { contains: (name: string) => name in stores },
    close: () => undefined,
    transaction: (name: string) => {
      const tx = {
        oncomplete: null as null | (() => void),
        objectStore: () => ({
          get: (key: string) => request(stores[name]!.get(key)),
          getAll: () => request([...stores[name]!.values()]),
          put: (value: { daemon_id?: string }, key?: string) => { stores[name]!.set(key ?? value.daemon_id!, value); },
          delete: (key: string) => { stores[name]!.delete(key); },
        }),
      };
      realSetTimeout(() => tx.oncomplete?.(), 0);
      return tx;
    },
  };
  return { open: () => request(db) };
}

export async function settle(): Promise<void> {
  await act(async () => {
    for (let turn = 0; turn < 10; turn++) await new Promise((resolve) => realSetTimeout(resolve, 0));
  });
}

/** Advance the fake clock, letting each step's socket replies arrive. */
export async function advance(ms: number): Promise<void> {
  for (let passed = 0; passed < ms; passed += 1_000) {
    await act(async () => { jest.advanceTimersByTime(Math.min(1_000, ms - passed)); });
    await settle();
  }
}

export async function fire(target: "document" | "window", type: string): Promise<void> {
  await act(async () => {
    (target === "document" ? happy.document : happy).dispatchEvent(new happy.Event(type));
  });
  await settle();
}

function setVisibility(state: "visible" | "hidden"): void {
  Object.defineProperty(document, "visibilityState", { value: state, configurable: true });
}

export async function hidePage(): Promise<void> {
  setVisibility("hidden");
  await fire("document", "visibilitychange");
}

/** A returning page gets both events, as browsers deliver them. */
export async function showPage(): Promise<void> {
  setVisibility("visible");
  await act(async () => {
    happy.document.dispatchEvent(new happy.Event("visibilitychange"));
    happy.dispatchEvent(new happy.Event("pageshow"));
  });
  await settle();
}

/** `hold` stalls the computer's replies from the start, for a dial caught mid-way. */
export async function openPage(state: "visible" | "hidden", hold: HoldStage = "none"): Promise<void> {
  await resetBoardTestDOM();
  setVisibility(state);
  const url = happy.location.href;
  happy.happyDOM.setURL("https://demo-mac.tail1234.ts.net/");
  restore.push(() => happy.happyDOM.setURL(url));
  replace(navigator, "language", "zh-CN");
  replace(navigator, "languages", ["zh-CN"]);
  SessionSocket.instances = [];
  SessionSocket.hold = hold;
  SessionSocket.respond = null;
  // Start an hour back: advancing must not leave records stamped in the future
  // for later test files in this process.
  jest.useFakeTimers({ now: Date.now() - 3_600_000 });
  restore.push(() => jest.useRealTimers());
  for (const key of TIMERS) replace(happy, key, (...args: unknown[]) => (globalThis[key] as (...a: unknown[]) => unknown)(...args));
  replace(globalThis, "WebSocket", SessionSocket);
  replace(globalThis, "indexedDB", memoryIndexedDB());
  replace(globalThis, "fetch", async () => new Response(JSON.stringify({ protocol: 2, build: "test" })));
  replace(navigator, "onLine", true);
  app = await import("../src/app/bootstrap");
  // Another test file may have left an app running or the phone offline.
  await act(async () => { app!.stopApplication(); });
  await resetStores();
  await act(async () => { app!.startApplication(); });
  await settle();
}

async function resetStores(): Promise<void> {
  const { closeComputerSession } = await import("../src/features/connection/controller");
  const store = await import("../src/features/connection/connection-store");
  const catalog = await import("../src/features/computers/catalog-store");
  await act(async () => {
    closeComputerSession(socketPair.daemonId);
    store.setConnectFailure("");
    store.setRetryingUnreachable(false);
    store.setDialDeferred(false);
    store.setNetworkOnline(true);
    store.setPhase("boot");
    catalog.setCredential(null);
    catalog.setComputers([]);
  });
}

export async function closePage(): Promise<void> {
  await act(async () => { app?.stopApplication(); });
  await resetStores();
  for (const socket of SessionSocket.instances) socket.finishClose();
  SessionSocket.instances = [];
  SessionSocket.hold = "none";
  for (const undo of restore.reverse()) undo();
  restore = [];
  setVisibility("hidden");
}

export const dials = (): number => SessionSocket.instances.length;
export const pageText = (): string => document.body.textContent ?? "";
export const phaseName = async (): Promise<string> => (await import("../src/features/connection/connection-store")).phase();

export async function clickButton(label: string): Promise<void> {
  const button = [...document.querySelectorAll("button")].find((item) => item.textContent === label);
  if (!button) throw new Error(`missing button ${label}: ${pageText().slice(0, 300)}`);
  await act(async () => { button.click(); });
  await settle();
}

/** The computer drops this page's newest session because another page connected. */
export async function kick(): Promise<void> {
  await act(async () => { SessionSocket.instances.at(-1)!.reject("kicked"); });
  await settle();
}

/** Let one dial reach the computer and be answered with an error. */
export async function failNextDial(code: string, start: () => Promise<void>): Promise<void> {
  SessionSocket.hold = "bound";
  const before = dials();
  await start();
  if (dials() !== before + 1) throw new Error(`expected one dial, saw ${dials() - before}`);
  SessionSocket.hold = "none";
  await act(async () => { SessionSocket.instances.at(-1)!.reject(code); });
  await settle();
}
