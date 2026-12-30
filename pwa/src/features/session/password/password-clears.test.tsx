import { afterEach, describe, expect, test } from "bun:test";
import { act } from "react";
import {
  field, flush, menuRow, openPasswordPage, press, recordingSession, setupGuidedPane, sheetOpen, teardownPane, typePassword,
} from "../../../../test-support/password-sheet";
import { visibleNotice } from "../../../app/notices-store";
import { setScreen } from "../../../app/navigation-store";
import { ProtocolError } from "../../../lib/protocol/errors";
import { attachLiveSession } from "../../computers/catalog-store";
import { setNetworkOnline } from "../../connection/connection-store";
import { openPaneMenu } from "../guided/pane-menu";
import { selectPane } from "../session-store";

const UNCERTAIN = "不确定是否已送达，请先看屏幕，再决定要不要重输。";

function setHidden(hidden: boolean): void {
  Object.defineProperty(document, "visibilityState", { value: hidden ? "hidden" : "visible", configurable: true });
  act(() => { document.dispatchEvent(new window.Event("visibilitychange")); });
}

const click = (selector: string) => act(() => { document.querySelector<HTMLButtonElement>(selector)!.click(); });

afterEach(async () => {
  setNetworkOnline(true);
  await teardownPane();
});

type Fixture = ReturnType<typeof recordingSession>;
const departures: Array<[string, (fixture: Fixture) => void]> = [
  ["another pane is selected", () => act(() => selectPane("p2"))],
  ["the pane screen is left", () => act(() => setScreen("home"))],
  ["the session is replaced", () => act(() => { attachLiveSession(recordingSession().session); })],
  ["the session disconnects", ({ emit }) => emit({ type: "disconnected", code: "disconnected" })],
  ["the session starts reconnecting", ({ emit }) => emit({ type: "reconnecting" })],
  ["the phone goes offline", () => act(() => setNetworkOnline(false))],
  ["the page goes to the background", () => setHidden(true)],
  ["the close button is pressed", () => click("dialog.sheet .sheet-close")],
  ["Cancel is pressed", () => click("dialog.sheet .password-actions .btn:not(.btn-primary)")],
];

describe("typed text is dropped and the page closed", () => {
  for (const [name, leave] of departures) {
    // covers: A4
    test(`when ${name}`, async () => {
      const fixture = recordingSession();
      await setupGuidedPane(fixture.session);
      openPasswordPage();
      const input = typePassword("invented-demo");
      leave(fixture);
      expect(input.value).toBe("");
      expect(sheetOpen()).toBeFalse();
      expect(fixture.calls).toEqual([]);
    });
  }

  // covers: A4
  test("when the reader steps back to the menu", async () => {
    await setupGuidedPane(recordingSession().session);
    openPasswordPage();
    const input = typePassword("invented-demo");
    click("dialog.sheet .sheet-back");
    expect(input.value).toBe("");
    expect(field()).toBeNull();
  });
});

// covers: A4
test("a page opened after the pane already changed closes at once", async () => {
  const fixture = recordingSession();
  await setupGuidedPane(fixture.session);
  act(openPaneMenu);
  act(() => selectPane("p2"));
  act(() => menuRow()!.click());
  await flush();
  expect(sheetOpen()).toBeFalse();
});

describe("leaving during a send", () => {
  async function sendThenHold() {
    let reject!: (error: unknown) => void;
    const fixture = recordingSession({ sendText: () => new Promise((_resolve, no) => { reject = no; }) });
    await setupGuidedPane(fixture.session);
    openPasswordPage();
    typePassword("invented-demo");
    await press("发送");
    const fail = async (code: string) => {
      await act(async () => { reject(new ProtocolError(code, "fixture")); });
      await flush();
    };
    return { ...fixture, fail };
  }

  // covers: A4
  test("a disconnect closes the page and the doubt is reported once the connection is back", async () => {
    const { emit, fail, calls } = await sendThenHold();
    emit({ type: "disconnected", code: "disconnected" });
    expect(sheetOpen()).toBeFalse();
    await fail("unknown_outcome");
    emit({ type: "connected" });
    await flush();
    expect(visibleNotice()?.text).toBe(UNCERTAIN);
    expect(calls).toHaveLength(1);
  });

  // covers: A4
  test("a result arriving in the background is reported after returning", async () => {
    const { fail, calls } = await sendThenHold();
    setHidden(true);
    expect(sheetOpen()).toBeFalse();
    await fail("unknown_outcome");
    expect(visibleNotice()).toBeNull();
    setHidden(false);
    await flush();
    expect(visibleNotice()?.text).toBe(UNCERTAIN);
    expect(calls).toHaveLength(1);
  });

  // covers: A4
  test("a late result never shows on the pane switched to", async () => {
    const { fail, calls } = await sendThenHold();
    act(() => selectPane("p2"));
    await fail("unknown_outcome");
    expect(visibleNotice()).toBeNull();
    act(() => selectPane("p1"));
    expect(visibleNotice()?.text).toBe(UNCERTAIN);
    expect(calls).toHaveLength(1);
  });

  // covers: A4
  test("a disconnect after the doubt is shown keeps it readable", async () => {
    const { emit, fail } = await sendThenHold();
    await fail("unknown_outcome");
    emit({ type: "disconnected", code: "disconnected" });
    emit({ type: "connected" });
    await flush();
    expect(sheetOpen()).toBeFalse();
    expect(visibleNotice()?.text).toBe(UNCERTAIN);
  });
});
