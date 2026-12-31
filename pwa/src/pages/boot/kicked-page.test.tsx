import {
  advance, clickButton, closePage, dials, failNextDial, fire, hidePage, kick, openPage, pageText, phaseName, showPage,
} from "../../../test-support/page-harness";
import { SessionSocket } from "../../../test-support/session-socket-fixture";
import { afterEach, describe, expect, test } from "bun:test";
import { act } from "react";
import { setLang } from "../../lib/i18n";

afterEach(closePage);

async function kickedPage(): Promise<void> {
  await openPage("visible");
  expect(await phaseName()).toBe("live");
  await kick();
}

const title = () => document.querySelector(".host-title-line")?.textContent;

describe("a page another page took over", () => {
  // covers: A3
  test("no timed redial after kicked; Continue here dials once", async () => {
    await kickedPage();
    await advance(60_000);
    await fire("window", "online");
    await fire("window", "pageshow");
    expect(dials()).toBe(1);
    expect(pageText()).toContain("已在另一个页面打开");
    await clickButton("在这里继续");
    await advance(1_000);
    expect(dials()).toBe(2);
    expect(await phaseName()).toBe("live");
  });

  // covers: A4
  test("reconnects when shown again after being kicked while visible", async () => {
    await kickedPage();
    await hidePage();
    await advance(30_000);
    expect(dials()).toBe(1);
    expect(title()).toBe("已在另一个页面打开");
    await showPage();
    expect(dials()).toBe(2);
    expect(await phaseName()).toBe("live");
  });

  // covers: A4
  test("reconnects when shown again after being kicked while hidden", async () => {
    await openPage("visible");
    await hidePage();
    await kick();
    await advance(30_000);
    expect(dials()).toBe(1);
    expect(title()).toBe("已在另一个页面打开");
    await showPage();
    expect(dials()).toBe(2);
  });

  // covers: A8
  test("says it was taken over, with one button and no troubleshooting", async () => {
    await kickedPage();
    expect(title()).toBe("已在另一个页面打开");
    expect(document.querySelector(".kicked-main h1")?.textContent).toBe("已在另一个页面打开");
    expect(document.querySelector(".kicked-main p")?.textContent).toBe("同一部手机一次只能有一个页面连接。这个页面已暂停，电脑没有问题。");
    expect([...document.querySelectorAll(".kicked-main button")].map((button) => button.textContent)).toEqual(["在这里继续"]);
    expect(document.querySelector(".conn-path-card, .conn-steps, .conn-retry-note")).toBeNull();
    expect(pageText()).not.toContain("另一个窗口接管");
  });

  // covers: A8
  test("shows the connecting button while it reconnects, and keeps the computer menu", async () => {
    await kickedPage();
    SessionSocket.hold = "bound";
    await clickButton("在这里继续");
    const button = document.querySelector<HTMLButtonElement>(".kicked-main button")!;
    expect(button.textContent).toBe("正在连接…");
    expect(button.disabled).toBeTrue();
    await act(async () => { document.querySelector<HTMLButtonElement>(".host-title")!.click(); });
    expect(document.querySelector("dialog")?.textContent).toContain("电脑");
  });

  // covers: A8
  test("speaks English", async () => {
    await kickedPage();
    await act(async () => { setLang("en"); });
    expect(title()).toBe("Open in another page");
    expect(document.querySelector(".kicked-main h1")?.textContent).toBe("Open in another page");
    expect(document.querySelector(".kicked-main p")?.textContent)
      .toBe("Only one page per phone can be connected at a time. This page is paused. Your computer is fine.");
    expect(document.querySelector(".kicked-main button")?.textContent).toBe("Continue here");
  });

  test("ordinary failure still retries every 15 seconds", async () => {
    await failNextDial("daemon_offline", () => openPage("visible", "bound"));
    expect(pageText()).toContain("按顺序排查");
    expect(dials()).toBe(1);
    await advance(14_000);
    expect(dials()).toBe(1);
    await advance(2_000);
    expect(dials()).toBe(2);
  });
});
