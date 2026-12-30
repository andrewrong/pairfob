import { afterEach, expect, test } from "bun:test";

// Loaded after the renderer stand-in is registered, so the page and the bridge share one module graph.
const { setupTerminalPane, teardownTerminalPane } = await import("../../../../test-support/password-terminal");
const { flush, openPasswordPage, press, sheetOpen, typePassword } = await import("../../../../test-support/password-sheet");

afterEach(teardownTerminalPane);

// covers: A2
test("Send in the terminal view writes the text and Enter once", async () => {
  const { written, calls } = await setupTerminalPane(() => Promise.resolve({}));

  openPasswordPage();
  expect(document.querySelector("dialog.sheet .pane-where code")?.textContent).toBe("[sudo] password for demo:");
  typePassword("invented demo é");
  await press("发送");
  await flush();

  expect(written.join("")).toBe("invented demo é\r");
  expect(calls.filter(([method]) => method === "sendText" || method === "sendKeys")).toEqual([]);
  expect(sheetOpen()).toBeFalse();
});
