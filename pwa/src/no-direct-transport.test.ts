import { expect, test } from "bun:test";
import { existsSync, readdirSync, readFileSync, statSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { join } from "node:path";

const root = fileURLToPath(new URL(".", import.meta.url));

function sources(dir: string): string[] {
  return readdirSync(dir).flatMap((name) => {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) return sources(path);
    return /\.(ts|tsx)$/.test(name) && name !== "no-direct-transport.test.ts" ? [path] : [];
  });
}

// covers: A1
test("phone has no direct-connection modules", () => {
  for (const name of ["direct-frame", "direct-peer", "direct-retry-policy", "data-channel", "session-upgrade", "transport-switch"]) {
    expect(existsSync(join(root, "lib/protocol", `${name}.ts`))).toBe(false);
  }
});

// covers: A1
test("phone source has no WebRTC or P2P network-mode code", () => {
  const banned = new RegExp(["RTC" + "PeerConnection", "RTC" + "DataChannel", "waiting-" + "p2p", "network" + "P2P", "requireAttachment" + "P2P"].join("|"), "i");
  const hits = sources(root).filter((path) => banned.test(readFileSync(path, "utf8")));
  expect(hits).toEqual([]);
});
