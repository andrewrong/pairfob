import { afterEach, expect, test } from "bun:test";
import { act } from "react";
import {
  button, field, flush, openPasswordPage, press, recordingSession, settle, setupGuidedPane, sheetOpen, teardownPane, typePassword,
} from "../../../../test-support/password-sheet";
import { messageOf } from "../../../lib/notices";
import { ProtocolError } from "../../../lib/protocol/errors";

afterEach(teardownPane);

// covers: A8
test("while sending the field is empty and read-only, not disabled, and one press stays one request", async () => {
  const { session, calls } = recordingSession({ sendText: () => new Promise(() => undefined) });
  await setupGuidedPane(session);
  openPasswordPage();
  typePassword("invented-demo");
  await press("发送");

  expect(field()!.value).toBe("");
  expect(field()!.readOnly).toBeTrue();
  expect(field()!.disabled).toBeFalse();
  expect(button("取消")!.disabled).toBeTrue();
  expect(button("发送中…")!.disabled).toBeTrue();
  expect(button("发送中…")!.getAttribute("aria-busy")).toBe("true");
  await act(async () => { button("发送中…")!.click(); await settle(); });
  expect(calls).toHaveLength(1);
});

// covers: A8
test("a definite failure shows the existing error copy and lets the reader type again", async () => {
  const { session } = recordingSession({ sendText: () => Promise.reject(new ProtocolError("pane_not_found", "fixture")) });
  await setupGuidedPane(session);
  openPasswordPage();
  typePassword("invented-demo");
  await press("发送");
  await flush();

  expect(sheetOpen()).toBeTrue();
  expect(document.querySelector('dialog.sheet [role="alert"]')?.textContent).toBe(messageOf(new ProtocolError("pane_not_found", "")));
  expect(field()!.value).toBe("");
  expect(field()!.readOnly).toBeFalse();
  expect(button("取消")!.disabled).toBeFalse();
  expect(button("发送")!.disabled).toBeTrue();
});

// covers: A1
test("text with a line break is neither taken from the clipboard nor sent", async () => {
  const { session, calls } = recordingSession();
  await setupGuidedPane(session);
  openPasswordPage();
  const paste = new window.Event("paste", { bubbles: true, cancelable: true });
  Object.defineProperty(paste, "clipboardData", { value: { getData: () => "invented\ndemo" } });
  act(() => { field()!.dispatchEvent(paste); });

  expect(paste.defaultPrevented).toBeTrue();
  expect(document.querySelector('dialog.sheet [role="alert"]')?.textContent).toBe("密码不能包含换行。");
  expect(calls).toEqual([]);
});
