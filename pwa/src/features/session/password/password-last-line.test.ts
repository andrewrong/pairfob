import { afterEach, expect, test } from "bun:test";

// Loaded after the renderer stand-in is registered, so the page and the bridge share one module graph.
const { setupTerminalPane, teardownTerminalPane } = await import("../../../../test-support/password-terminal");
const { openPasswordPage } = await import("../../../../test-support/password-sheet");

afterEach(teardownTerminalPane);

const lastLine = () => document.querySelector("dialog.sheet .pane-where code")?.textContent;

test("the last screen line follows new terminal frames while the page is open", async () => {
  const { emit } = await setupTerminalPane(() => Promise.resolve({}));
  openPasswordPage();
  expect(lastLine()).toBe("[sudo] password for demo:");

  const terminalId = `term_${"a".repeat(32)}`;
  emit({
    type: "terminal_frame",
    terminalId,
    terminalFrame: {
      terminalId, sequence: "1", width: 80, height: 24, full: true, index: 0, count: 1,
      data: new TextEncoder().encode("Sorry, try again."),
    },
  });

  expect(lastLine()).toBe("Sorry, try again.");
});
