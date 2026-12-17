import { afterEach, beforeEach, expect, test } from "bun:test";
import { act } from "react";
import { resetBoardTestDOM } from "../../../../test-support/dom";
import { renderReact, unmountReact } from "../../../../test-support/react-harness";
import { WorkspaceSnapshotRestorer } from "../../../../test-support/workspace-snapshot-restore";
import { appRoot } from "../../../app/dom-root";
import { setLang } from "../../../lib/i18n";
import type { LiveSession } from "../../../lib/protocol/session-types";
import { attachLiveSession } from "../../computers/catalog-store";
import { applySnapshot, selectedAgent } from "../../dashboard/catalog-store";
import { selectPane } from "../session-store";
import { applyTrace, chatSnapshot, resetTrace } from "./trace-store";
import { createPromptProgress } from "./prompt-progress";
import { PromptProgressView } from "./prompt-progress-view";
import { startSlashCheck } from "./slash-check";

const restorer = new WorkspaceSnapshotRestorer();
const snapshot = { panes: [{ pane_id: "slash-pane", workspace_id: "w", agent: "claude", agent_status: "idle", agent_instance_id: "a", state_change_seq: 1 }] };
beforeEach(async () => {
  await resetBoardTestDOM(); unmountReact(); restorer.capture();
  act(() => { setLang("zh"); selectPane("slash-pane"); applySnapshot(snapshot); resetTrace(); });
});
afterEach(() => { unmountReact(); act(() => { resetTrace(); attachLiveSession(null); restorer.restore(); selectPane(""); }); });

type Calls = { reads: unknown[][]; keys: unknown[][] };
function fakeSession(screen: string | Error): { session: LiveSession; calls: Calls } {
  const calls: Calls = { reads: [], keys: [] };
  const session = {
    paneRead: async (...args: unknown[]) => { calls.reads.push(args); if (screen instanceof Error) throw screen; return { text: screen }; },
    sendKeys: async (...args: unknown[]) => { calls.keys.push(args); return {}; },
  } as unknown as LiveSession;
  return { session, calls };
}
const noWait = async () => {};
function begin() {
  const progress = { ...createPromptProgress(selectedAgent()!), phase: "submitted" as const };
  act(() => applyTrace({ promptProgress: progress }));
  return progress;
}
const stuckScreen = "● earlier output\n\n────────\n❯ /rename freshrss-rsshub\n────────\n  ? for shortcuts\n";
const doneScreen = "● Renamed\n\n────────\n❯ \n────────\n  ? for shortcuts\n";

test("slash command left in input is reported as not run", async () => {
  // covers: A1
  const { session, calls } = fakeSession(stuckScreen);
  const progress = begin();
  renderReact(<PromptProgressView />);
  await act(() => startSlashCheck(session, "slash-pane", "/rename freshrss-rsshub", progress, noWait));
  expect(appRoot().textContent).toContain("斜杠命令还在输入框里，没有执行");
  expect(appRoot().querySelector("button")?.textContent).toContain("再按一次回车");
  expect(calls.reads).toHaveLength(1);
  expect(calls.keys).toHaveLength(0);
});

test("slash retry enter is sent only on tap", async () => {
  // covers: A2
  const { session, calls } = fakeSession(stuckScreen);
  const progress = begin();
  renderReact(<PromptProgressView />);
  await act(() => startSlashCheck(session, "slash-pane", "/rename freshrss-rsshub", progress, noWait));
  expect(calls.keys).toHaveLength(0);
  act(() => attachLiveSession(session));
  await act(async () => { appRoot().querySelector("button")!.click(); });
  expect(calls.keys).toHaveLength(1);
  expect(calls.keys[0]![0]).toBe("slash-pane");
  expect(calls.keys[0]![1]).toEqual(["enter"]);
  expect(chatSnapshot().promptProgress?.slash).toBeUndefined();
  expect(appRoot().querySelector("button")).toBeNull();
});

test("submitted slash command does not show stalled", async () => {
  // covers: A3
  const { session, calls } = fakeSession(doneScreen);
  const progress = { ...begin(), startedAt: Date.now() - 20000 };
  act(() => applyTrace({ promptProgress: progress }));
  renderReact(<PromptProgressView />);
  await act(() => startSlashCheck(session, "slash-pane", "/rename freshrss-rsshub", progress, noWait));
  expect(appRoot().textContent).toContain("斜杠命令已发送，本地命令不会显示处理中");
  expect(appRoot().textContent).not.toContain("请勿重复发送");
  expect(appRoot().querySelector("button")).toBeNull();
  expect(calls.keys).toHaveLength(0);
});

test("slash check read failure is reported without retry button", async () => {
  // covers: A4
  const { session } = fakeSession(new Error("timeout"));
  const progress = begin();
  renderReact(<PromptProgressView />);
  await act(() => startSlashCheck(session, "slash-pane", "/rename freshrss-rsshub", progress, noWait));
  expect(appRoot().textContent).toContain("无法确认斜杠命令是否执行，请看终端");
  expect(appRoot().querySelector("button")).toBeNull();
});

test("plain prompt skips slash check", async () => {
  // covers: A5
  const { session, calls } = fakeSession(stuckScreen);
  const progress = { ...begin(), startedAt: Date.now() - 9000 };
  act(() => applyTrace({ promptProgress: progress }));
  renderReact(<PromptProgressView />);
  await act(() => startSlashCheck(session, "slash-pane", "hello there", progress, noWait));
  expect(calls.reads).toHaveLength(0);
  expect(chatSnapshot().promptProgress?.slash).toBeUndefined();
  expect(appRoot().textContent).toContain("尚未观察到处理开始");
});
