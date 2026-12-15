import { describe, expect, test } from "bun:test";

import { parseTermMode, resolveTermMode } from "./terminal-mode.ts";

describe("terminal mode policy", () => {
  test("defaults invalid or missing preferences to auto", () => {
    expect(parseTermMode("auto")).toBe("auto");
    expect(parseTermMode("guided")).toBe("guided");
    expect(parseTermMode("full")).toBe("full");
    expect(parseTermMode("agent")).toBe("agent");
    expect(parseTermMode("nope")).toBe("auto");
    expect(parseTermMode(null, "full")).toBe("full");
  });

  test("auto selects terminal only with full-terminal support", () => {
    expect(resolveTermMode("auto", { fullTerminalAvailable: true, phone: false, agentAvailable: false })).toBe("full");
    expect(resolveTermMode("auto", { fullTerminalAvailable: false, phone: false, agentAvailable: false })).toBe("guided");
  });

  test("explicit modes override the automatic context", () => {
    const unavailable = { fullTerminalAvailable: false, phone: false, agentAvailable: false };
    expect(resolveTermMode("full", unavailable)).toBe("full");
    expect(resolveTermMode("guided", unavailable)).toBe("guided");
    expect(resolveTermMode("agent", unavailable)).toBe("agent");
  });

  test("new: auto on a phone with an agent resolves to agent", () => {
    expect(resolveTermMode("auto", { fullTerminalAvailable: true, phone: true, agentAvailable: true })).toBe("agent");
  });

  test("new: auto on a phone without an agent resolves to guided", () => {
    expect(resolveTermMode("auto", { fullTerminalAvailable: true, phone: true, agentAvailable: false })).toBe("guided");
  });

  test("new: an explicit full on a phone stays full", () => {
    const phone = { fullTerminalAvailable: true, phone: true, agentAvailable: true };
    expect(resolveTermMode("full", phone)).toBe("full");
    expect(resolveTermMode("guided", phone)).toBe("guided");
    expect(resolveTermMode("agent", phone)).toBe("agent");
  });

  test("new: desktop auto is unchanged", () => {
    for (const agentAvailable of [true, false]) {
      expect(resolveTermMode("auto", { fullTerminalAvailable: true, phone: false, agentAvailable })).toBe("full");
      expect(resolveTermMode("auto", { fullTerminalAvailable: false, phone: false, agentAvailable })).toBe("guided");
    }
  });
});
