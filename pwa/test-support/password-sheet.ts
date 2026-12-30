/** Drives the password page the way a reader does: pane menu, row, field, buttons. */
import { resetBoardTestDOM } from "./dom";
import { closeTestDialogs } from "./close-dialogs";
import { act } from "react";
import { attachLiveSession } from "../src/features/computers/catalog-store";
import { setNetworkOnline, setPhase } from "../src/features/connection/connection-store";
import { setScreen } from "../src/app/navigation-store";
import { setComposeDraft, setComposeLive } from "../src/features/session/compose-store";
import { applyPaneRead, selectPane, setAgentChat, setFullTerminal } from "../src/features/session/session-store";
import { setOperationBusy } from "../src/features/operations/capabilities-store";
import { replaceAgentsFromSnapshot } from "../src/features/dashboard/catalog-store";
import { setPaneTermMode } from "../src/features/settings/preferences-store";
import { clearNotice } from "../src/app/notices-store";
import { openPaneMenu } from "../src/features/session/guided/pane-menu";
import type { LiveSession, SessionEvent } from "../src/lib/protocol/client";

export type Call = [method: string, ...args: unknown[]];

/** A connected session that records every request made of it. */
export function recordingSession(replies: Record<string, (...args: unknown[]) => unknown> = {}) {
  const calls: Call[] = [];
  const listeners = new Set<(event: SessionEvent) => void>();
  const state = { connected: true };
  const own: Record<string, unknown> = {
    isConnected: () => state.connected,
    isChecking: () => false,
    connectionRecovery: () => undefined,
    onEvent: (listener: (event: SessionEvent) => void) => {
      listeners.add(listener);
      return () => { listeners.delete(listener); };
    },
  };
  const session = new Proxy(own, {
    get(target, name) {
      if (typeof name !== "string" || name === "then") return undefined;
      target[name] ??= (...args: unknown[]) => {
        calls.push([name, ...args]);
        return replies[name] ? replies[name](...args) : Promise.resolve({});
      };
      return target[name];
    },
  }) as unknown as LiveSession;
  const emit = (event: SessionEvent) => {
    state.connected = event.type === "connected";
    act(() => { for (const listener of [...listeners]) listener(event); });
  };
  return { session, calls, emit };
}

export function seedPanes(): void {
  const card = (pane_id: string, label: string) => ({ pane_id, workspace_id: "w1", tab_id: "t1", cwd: "/demo", agent: "codex", agent_status: "idle", label });
  replaceAgentsFromSnapshot({
    workspaces: [{ workspace_id: "w1", label: "demo", cwd: "/demo" }],
    tabs: [{ tab_id: "t1", workspace_id: "w1", label: "main" }],
    panes: [card("p1", "demo-server"), card("p2", "demo-other")],
  });
}

export const SCREEN_TEXT = "demo@demo-server:~$ sudo apt update\n\x1b[1m[sudo] password for demo:\x1b[0m \n\n";

export async function setupGuidedPane(session: LiveSession): Promise<void> {
  await resetBoardTestDOM();
  setPhase("live");
  setNetworkOnline(true);
  setScreen("pane");
  selectPane("p1");
  setFullTerminal(false);
  setAgentChat(false);
  setComposeLive(false);
  setComposeDraft("");
  setPaneTermMode("p1", "guided");
  setOperationBusy(false);
  clearNotice();
  attachLiveSession(session);
  seedPanes();
  applyPaneRead(SCREEN_TEXT, "h-demo");
}

export async function teardownPane(): Promise<void> {
  await act(async () => {
    closeTestDialogs();
    await settle();
  });
  act(() => {
    clearNotice();
    attachLiveSession(null);
    setFullTerminal(false);
    setAgentChat(false);
    selectPane("");
    applyPaneRead("", "");
    replaceAgentsFromSnapshot({ workspaces: [], tabs: [], panes: [] });
  });
}

export const settle = () => new Promise<void>((resolve) => setTimeout(resolve, 10));
export const flush = () => act(settle);

const sheet = () => document.querySelector<HTMLDialogElement>("dialog.sheet[open]");
export const sheetOpen = () => sheet() !== null;
export const menuRow = () => [...document.querySelectorAll<HTMLButtonElement>("dialog.sheet .menu-row")]
  .find((row) => row.querySelector(".menu-row-label")?.textContent === "输入密码");
export const field = () => document.querySelector<HTMLInputElement>('dialog.sheet input[aria-label="密码"]');
export const button = (text: string) => [...document.querySelectorAll<HTMLButtonElement>("dialog.sheet .password-page .create-footer button")]
  .find((node) => node.textContent === text);

export function openPasswordPage(): void {
  act(openPaneMenu);
  const row = menuRow();
  if (!row) throw new Error("the pane menu has no password row");
  act(() => row.click());
}

export function typePassword(text: string): HTMLInputElement {
  const input = field();
  if (!input) throw new Error("no password field");
  act(() => {
    input.value = text;
    input.dispatchEvent(new window.Event("input", { bubbles: true }));
  });
  return input;
}

export async function press(text: string): Promise<void> {
  const node = button(text);
  if (!node) throw new Error(`no ${text} button`);
  await act(async () => { node.click(); await settle(); });
}
