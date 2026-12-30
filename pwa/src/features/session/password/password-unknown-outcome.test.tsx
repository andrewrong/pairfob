import { afterEach, describe, expect, test } from "bun:test";
import { visibleNotice } from "../../../app/notices-store";
import { ProtocolError } from "../../../lib/protocol/errors";

// Loaded after the renderer stand-in is registered, so the page and the bridge share one module graph.
const { setupTerminalPane, teardownTerminalPane } = await import("../../../../test-support/password-terminal");
const {
  button, field, flush, openPasswordPage, press, recordingSession, setupGuidedPane, sheetOpen, typePassword,
} = await import("../../../../test-support/password-sheet");

afterEach(teardownTerminalPane);

const UNCERTAIN = "不确定是否已送达，请先看屏幕，再决定要不要重输。";

// covers: A3
for (const code of ["unknown_outcome", "partial_failure", "bad_message"]) {
  test(`${code}: the field is emptied, the reader is told to look first, and nothing else is requested`, async () => {
    const { session, calls } = recordingSession({ sendText: () => Promise.reject(new ProtocolError(code, "fixture")) });
    await setupGuidedPane(session);
    openPasswordPage();
    typePassword("invented-demo");
    await press("发送");
    await flush();

    expect(document.querySelector('dialog.sheet [role="alert"]')?.textContent).toBe(UNCERTAIN);
    expect(field()!.value).toBe("");
    expect(field()!.disabled).toBeTrue();
    expect(document.querySelector(".password-eye")).toBeNull();
    expect(button("发送")).toBeUndefined();
    expect(calls).toEqual([["sendText", "p1", "invented-demo", true]]);

    await press("关闭");
    expect(sheetOpen()).toBeFalse();
    expect(calls).toHaveLength(1);
  });
}

describe("terminal view", () => {
  /** Sends with every terminal input left unanswered until the test answers it. */
  async function sendThenHold() {
    const waiting: Array<{ resolve: (value: unknown) => void; reject: (error: unknown) => void }> = [];
    const fixture = await setupTerminalPane(() => new Promise((resolve, reject) => { waiting.push({ resolve, reject }); }));
    openPasswordPage();
    typePassword("invented-demo");
    await press("发送");
    return {
      ...fixture,
      accept: async () => { waiting.shift()!.resolve({}); await flush(); },
      refuse: async (code: string) => { waiting.shift()!.reject(new ProtocolError(code, "fixture")); await flush(); },
    };
  }

  // covers: A3
  test("the page stays in the sending state until the computer accepted both the text and Enter", async () => {
    const { written, accept } = await sendThenHold();
    expect(written).toEqual(["invented-demo"]);
    expect(button("发送中…")?.disabled).toBeTrue();
    expect(field()!.value).toBe("");

    await accept();
    expect(written).toEqual(["invented-demo", "\r"]);
    expect(sheetOpen()).toBeTrue();

    await accept();
    expect(sheetOpen()).toBeFalse();
    expect(written).toHaveLength(2);
  });

  const expectDoubt = () => {
    expect(document.querySelector('dialog.sheet [role="alert"]')?.textContent).toBe(UNCERTAIN);
    expect(field()!.value).toBe("");
    expect(button("发送")).toBeUndefined();
    expect(button("关闭")).toBeDefined();
  };

  for (const code of ["unknown_outcome", "partial_failure", "bad_message"]) {
    // covers: A3
    test(`${code} for the text: the reader is told to look first and Enter is never written`, async () => {
      const { written, refuse } = await sendThenHold();
      await refuse(code);
      expectDoubt();
      expect(written).toEqual(["invented-demo"]);
    });
  }

  // covers: A3
  test("Enter refused after the text was accepted: the reader is told to look first", async () => {
    const { written, accept, refuse } = await sendThenHold();
    await accept();
    await refuse("disconnected");
    expectDoubt();
    expect(written).toEqual(["invented-demo", "\r"]);
  });

  test("a clear refusal of the text shows the usual error and leaves the field empty", async () => {
    const { written, refuse } = await sendThenHold();
    await refuse("disconnected");
    expect(document.querySelector('dialog.sheet [role="alert"]')?.textContent).toBe("连接已断开，正在自动恢复，请稍等。");
    expect(field()!.value).toBe("");
    expect(button("发送")?.disabled).toBeTrue();
    expect(written).toEqual(["invented-demo"]);
  });

  for (const [name, accepted] of [["the text", 0], ["Enter", 1]] as const) {
    // covers: A3
    test(`a disconnect while ${name} is unanswered: the doubt is reported once back and nothing is written again`, async () => {
      const { written, accept, emit } = await sendThenHold();
      for (let index = 0; index < accepted; index++) await accept();
      const before = [...written];
      emit({ type: "disconnected", code: "disconnected" });
      await flush();
      expect(sheetOpen()).toBeFalse();

      emit({ type: "connected" });
      await flush();
      await flush();
      expect(visibleNotice()?.text).toBe(UNCERTAIN);
      expect(written).toEqual(before);
    });
  }

  // covers: A3
  test("the terminal closing mid-send: the page itself reports the doubt", async () => {
    const { written, emit } = await sendThenHold();
    emit({ type: "terminal_closed", terminalId: `term_${"a".repeat(32)}`, reason: "fixture" });
    await flush();
    expectDoubt();
    expect(written).toEqual(["invented-demo"]);
  });
});
