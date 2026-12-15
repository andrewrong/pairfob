import { describe, expect, test } from "bun:test";
import { createTray, type TrayDeps } from "./attachments-tray.ts";

const img = (name: string) => new File([new Uint8Array(10)], name, { type: "image/png" });
const settle = () => new Promise((resolve) => setTimeout(resolve, 0));

function harness(overrides: Partial<TrayDeps> = {}) {
  const calls: string[] = [];
  const inserted: string[] = [];
  let live = 0;
  let maxLive = 0;
  const deps: TrayDeps = {
    compress: async (file) => file,
    upload: async (file, onProgress) => {
      calls.push(`upload:${file.name}`);
      live += 1;
      maxLive = Math.max(maxLive, live);
      onProgress(5, 10);
      await Promise.resolve();
      live -= 1;
      return `/repo/${file.name}`;
    },
    insert: (path) => { inserted.push(path); return true; },
    scopeKey: () => "pane-1",
    thumbnail: (file) => `blob:${file.name}`,
    revoke: () => undefined,
    ...overrides,
  };
  return { tray: createTray(deps), calls, inserted, maxLive: () => maxLive };
}

describe("attachment tray", () => {
  test("uploads picked images one after another and inserts each returned path without sending", async () => {
    // covers: A2
    const h = harness();
    h.tray.add([img("a.png"), img("b.png")]);
    await settle();
    expect(h.calls).toEqual(["upload:a.png", "upload:b.png"]);
    expect(h.maxLive()).toBe(1);
    expect(h.inserted).toEqual(["/repo/a.png", "/repo/b.png"]);
    expect(h.tray.items()).toEqual([]);
  });

  test("takes at most 4 images", async () => {
    // covers: A2
    const h = harness();
    h.tray.add(["1", "2", "3", "4", "5", "6"].map((n) => img(`${n}.png`)));
    await settle();
    expect(h.calls).toHaveLength(4);
  });

  test("a failed upload shows its reason and Retry uploads that image again from the start", async () => {
    // covers: A3
    let attempt = 0;
    const h = harness({
      upload: async (file) => {
        attempt += 1;
        if (attempt === 1) throw new Error("连接已断开");
        return `/repo/${file.name}`;
      },
    });
    h.tray.add([img("a.png")]);
    await settle();
    const [failed] = h.tray.items();
    expect(failed).toMatchObject({ name: "a.png", status: "failed", error: "连接已断开" });
    expect(h.inserted).toEqual([]);

    h.tray.retry(failed.id);
    await settle();
    expect(attempt).toBe(2);
    expect(h.inserted).toEqual(["/repo/a.png"]);
    expect(h.tray.items()).toEqual([]);
  });

  test("a failure does not stop the next image", async () => {
    // covers: A3
    const h = harness({
      upload: async (file) => {
        if (file.name === "a.png") throw new Error("坏了");
        return `/repo/${file.name}`;
      },
    });
    h.tray.add([img("a.png"), img("b.png")]);
    await settle();
    expect(h.inserted).toEqual(["/repo/b.png"]);
    expect(h.tray.items().map((i) => i.status)).toEqual(["failed"]);
  });

  test("Remove drops an item and releases its thumbnail", async () => {
    // covers: A3
    const revoked: string[] = [];
    const h = harness({ upload: async () => { throw new Error("x"); }, revoke: (url) => revoked.push(url) });
    h.tray.add([img("a.png")]);
    await settle();
    h.tray.remove(h.tray.items()[0].id);
    expect(h.tray.items()).toEqual([]);
    expect(revoked).toEqual(["blob:a.png"]);
  });

  test("a result that arrives after the pane changed is not inserted", async () => {
    // covers: A2
    let pane = "pane-1";
    const h = harness({ scopeKey: () => pane, upload: async (file) => { pane = "pane-2"; return `/repo/${file.name}`; } });
    h.tray.add([img("a.png")]);
    await settle();
    expect(h.inserted).toEqual([]);
    expect(h.tray.items()[0]).toMatchObject({ status: "failed" });
  });
});
