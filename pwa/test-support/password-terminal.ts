/** The password page on the complete terminal: the real app and bridge over a stand-in renderer. */
import { mock } from "bun:test";
import { act } from "react";
import type { SessionEvent } from "../src/lib/protocol/client";

class TestTerminal {
  cols = 80;
  rows = 24;
  modes = { applicationCursorKeysMode: false };
  options = {};
  line = "[sudo] password for demo:";
  buffer = { active: { length: 1, viewportY: 0, cursorX: 0, cursorY: 0, getLine: () => ({ translateToString: () => this.line, isWrapped: false }) } };
  _core = { _renderService: { dimensions: { css: { cell: { width: 8, height: 16 } } } } };
  loadAddon(): void {}
  open(mount: HTMLElement): void {
    const root = document.createElement("div");
    root.className = "xterm";
    const screen = document.createElement("div");
    screen.className = "xterm-screen";
    screen.append(document.createElement("canvas"));
    root.append(screen);
    mount.append(root);
  }
  resize(): void {}
  registerLinkProvider(): void {}
  onData(): void {}
  onBinary(): void {}
  onResize(): void {}
  input(): void {}
  focus(): void {}
  reset(): void {}
  write(data: Uint8Array, done?: () => void): void {
    this.line = new TextDecoder().decode(data);
    done?.();
  }
  dispose(): void {}
}

// happy-dom has no WebGL: only the renderer chunk is replaced.
mock.module("../src/features/session/full-terminal/full-terminal-loader", () => ({
  fullTerminalSupported: () => true,
  terminalWebglSupported: () => true,
  loadFullTerminalXterm: async () => ({
    Terminal: TestTerminal,
    FitAddon: class { fit(): void {} },
    WebglAddon: class { onContextLoss(): void {} },
  }),
  preloadFullTerminalXterm: () => {},
}));

const { flush, recordingSession, setupGuidedPane, teardownPane } = await import("./password-sheet");
const { mountApp, unmountApp } = await import("../src/app/mount");
const { registerSessionOwnerPreparer } = await import("../src/app/frame");
const { commitView } = await import("../src/app/host");
const { resetTransitionState } = await import("../src/app/transition");
const { registerSessionView } = await import("../src/features/session/register");
const { setFullTerminal } = await import("../src/features/session/session-store");
const { setPaneTermMode } = await import("../src/features/settings/preferences-store");
const { disposeFullTerminal, handleFullTerminalEvent, leaveFullTerminal } = await import("../src/features/session/full-terminal/full-terminal");

/** Opens pane p1 in the terminal view; `reply` answers each terminal input in turn. */
export async function setupTerminalPane(reply: (data: string) => Promise<unknown>) {
  const written: string[] = [];
  const fixture = recordingSession({
    terminalOpen: (paneId, cols, rows) => Promise.resolve({
      operationId: "op_AAECAwQFBgcICQoL", terminalId: `term_${"a".repeat(32)}`, paneId, cols, rows, encoding: "ansi",
    }),
    terminalInput: (_terminalId, _sequence, data) => {
      const text = new TextDecoder().decode(data as Uint8Array);
      written.push(text);
      return reply(text);
    },
  });
  await setupGuidedPane(fixture.session);
  registerSessionOwnerPreparer(registerSessionView);
  act(() => mountApp());
  act(() => {
    setFullTerminal(true);
    setPaneTermMode("p1", "full");
    commitView();
  });
  const opened = () => fixture.calls.some(([method]) => method === "terminalOpen");
  for (let attempt = 0; attempt < 50 && !opened(); attempt++) await flush();
  await flush();
  /** Delivers a session event to the terminal as well, as the app's session wiring does. */
  const emit = (event: SessionEvent) => {
    act(() => { handleFullTerminalEvent(event); });
    fixture.emit(event);
  };
  return { ...fixture, written, emit };
}

export async function teardownTerminalPane(): Promise<void> {
  await teardownPane();
  await act(async () => {
    await leaveFullTerminal({ rememberGuided: false, paint: false });
    disposeFullTerminal();
    unmountApp();
    registerSessionOwnerPreparer(null);
    resetTransitionState();
  });
}
