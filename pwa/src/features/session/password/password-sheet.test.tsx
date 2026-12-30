import { afterEach, beforeEach, expect, test } from "bun:test";
import { act } from "react";
import {
  button, field, menuRow, openPasswordPage, recordingSession, setupGuidedPane, sheetOpen, teardownPane, typePassword,
} from "../../../../test-support/password-sheet";
import { openPaneMenu } from "../guided/pane-menu";
import { setAgentChat, setFullTerminal } from "../session-store";
import { setPaneTermMode } from "../../settings/preferences-store";
import { setNetworkOnline } from "../../connection/connection-store";

beforeEach(async () => { await setupGuidedPane(recordingSession().session); });
afterEach(teardownPane);

const closeSheet = () => act(() => { document.querySelector<HTMLButtonElement>("dialog.sheet .pane-head-close")!.click(); });

// covers: A6
test("the pane menu offers password entry in the control and terminal views only", () => {
  act(openPaneMenu);
  expect(menuRow()?.disabled).toBeFalse();
  closeSheet();
  act(() => { setFullTerminal(true); setPaneTermMode("p1", "full"); });
  act(openPaneMenu);
  expect(menuRow()?.disabled).toBeFalse();
  closeSheet();
  act(() => { setFullTerminal(false); setAgentChat(true); setPaneTermMode("p1", "agent"); });
  act(openPaneMenu);
  expect(sheetOpen()).toBeTrue();
  expect(menuRow()).toBeUndefined();
});

// covers: A6
test("the row is off while the session is not connected", () => {
  act(() => setNetworkOnline(false));
  try {
    act(openPaneMenu);
    expect(menuRow()?.disabled).toBeTrue();
  } finally {
    act(() => setNetworkOnline(true));
  }
});

// covers: A6
test("the page names the pane and its last line, masks the field and holds Send until there is text", () => {
  openPasswordPage();
  const dialog = document.querySelector("dialog.sheet")!;
  expect(dialog.querySelector("h2")?.textContent).toBe("输入密码");
  expect(dialog.querySelector(".pane-where b")?.textContent).toBe("demo-server");
  expect(dialog.querySelector(".pane-where code")?.textContent).toBe("[sudo] password for demo:");
  const input = field()!;
  expect(input.type).toBe("password");
  for (const [name, value] of [["autocomplete", "off"], ["autocorrect", "off"], ["autocapitalize", "off"], ["spellcheck", "false"]]) {
    expect(input.getAttribute(name)).toBe(value);
  }
  expect(button("发送")!.disabled).toBeTrue();
  typePassword("invented-demo");
  expect(button("发送")!.disabled).toBeFalse();
  const eye = () => dialog.querySelector<HTMLButtonElement>(".password-eye")!;
  act(() => eye().click());
  expect(input.type).toBe("text");
  expect(eye().getAttribute("aria-label")).toBe("隐藏密码");
  act(() => eye().click());
  expect(input.type).toBe("password");
});
