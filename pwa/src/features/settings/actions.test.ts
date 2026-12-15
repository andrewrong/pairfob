import { resetTestDOM } from "../../../test-support/boot-dom";
import { afterEach, beforeEach, expect, test } from "bun:test";
import { attachLiveSession } from "../computers/catalog-store";
import { beginSettingsRead, resetRuntime, runtimeStore } from "../connection/runtime-store";
import { setScreen } from "../../app/navigation-store";
import { clearNotice } from "../../app/notices-store";
import type { LiveSession } from "../../lib/protocol/session-types";
import { refreshSettings, settingsReadStillOwned } from "./actions";

beforeEach(async () => { await resetTestDOM(); });

afterEach(() => {
  attachLiveSession(null);
  resetRuntime();
  setScreen("home");
  clearNotice();
});

test("a settings read for a replaced session cannot write the new panel", async () => {
  let resolveFirst!: (value: { devices: [] }) => void;
  const first = {
    isConnected: () => true,
    listDevices: () => new Promise<{ devices: [] }>(resolve => { resolveFirst = resolve; }),
  } as unknown as LiveSession;
  const second = {
    isConnected: () => true,
    listDevices: async () => ({ devices: [{ device_id: "dev_new", label: "Phone", current: true, self: true }] }),
  } as unknown as LiveSession;

  attachLiveSession(first);
  setScreen("settings");
  const pending = refreshSettings();
  attachLiveSession(second);
  beginSettingsRead();
  resolveFirst({ devices: [] });
  await pending;
  expect(runtimeStore.get().deviceList).toEqual([]);
  await refreshSettings();
  expect(runtimeStore.get().deviceList.map(device => device.device_id)).toEqual(["dev_new"]);
});

test("a runtime subscriber that switches computers cannot inherit the rest of the old device write", async () => {
  const old = {
    isConnected: () => true,
    listDevices: async () => ({ devices: [{ device_id: "OLD", label: "old", created_at: 1, self: false, connected: false }] }),
  } as unknown as LiveSession;
  const next = {
    isConnected: () => true,
    listDevices: async () => ({ devices: [] }),
  } as unknown as LiveSession;
  attachLiveSession(old);
  let switched = false;
  const stop = runtimeStore.subscribe(() => {
    if (switched || runtimeStore.get().deviceList[0]?.device_id !== "OLD") return;
    switched = true;
    attachLiveSession(next);
    resetRuntime();
  });
  try {
    await refreshSettings();
  } finally {
    stop();
  }
  expect(switched).toBeTrue();
  expect(settingsReadStillOwned(0, old)).toBeFalse();
  expect(runtimeStore.get().deviceList).toEqual([]);
});

test("loading publication that switches computers does not start the old session RPC", async () => {
  let aDevices = 0;
  const a = {
    isConnected: () => true,
    listDevices: async () => { aDevices += 1; return { devices: [] }; },
  } as unknown as LiveSession;
  const b = {
    isConnected: () => true,
    listDevices: async () => ({ devices: [] }),
  } as unknown as LiveSession;
  attachLiveSession(a);
  let switched = false;
  const stop = runtimeStore.subscribe(() => {
    if (switched || !runtimeStore.get().settingsLoading) return;
    switched = true;
    attachLiveSession(b);
    resetRuntime();
  });
  try {
    await refreshSettings();
  } finally {
    stop();
  }
  expect(switched).toBeTrue();
  expect(aDevices).toBe(0);
});

test("a newer settings read started during loading publication retires the outer RPC", async () => {
  let devices = 0;
  let inner: Promise<void> | undefined;
  const current = {
    isConnected: () => true,
    listDevices: async () => {
      devices += 1;
      return { devices: [{ device_id: "CURRENT", label: "now", created_at: 1, self: false, connected: false }] };
    },
  } as unknown as LiveSession;
  attachLiveSession(current);
  let reentered = false;
  const stop = runtimeStore.subscribe(() => {
    if (reentered || !runtimeStore.get().settingsLoading) return;
    reentered = true;
    inner = refreshSettings();
  });
  try {
    await refreshSettings();
    await inner;
  } finally {
    stop();
  }
  expect(reentered).toBeTrue();
  expect(devices).toBe(1);
  expect(runtimeStore.get().settingsLoading).toBeFalse();
  expect(runtimeStore.get().deviceList[0]?.device_id).toBe("CURRENT");
});

test("a runtime subscriber that switches computers cannot inherit the rest of the old device write", async () => {
  const old = {
    isConnected: () => true,
    listDevices: async () => ({ devices: [{ device_id: "OLD", label: "old", created_at: 1, self: false, connected: false }] }),
  } as unknown as LiveSession;
  const next = {
    isConnected: () => true,
    listDevices: async () => ({ devices: [] }),
  } as unknown as LiveSession;
  attachLiveSession(old);
  let switched = false;
  const stop = runtimeStore.subscribe(() => {
    if (switched || runtimeStore.get().deviceList[0]?.device_id !== "OLD") return;
    switched = true;
    attachLiveSession(next);
    resetRuntime();
  });
  try {
    await refreshSettings();
  } finally {
    stop();
  }
  expect(switched).toBeTrue();
  expect(settingsReadStillOwned(0, old)).toBeFalse();
  expect(runtimeStore.get().deviceList).toEqual([]);
});

test("loading publication that switches computers does not start the old session RPC", async () => {
  let aDevices = 0;
  const a = {
    isConnected: () => true,
    listDevices: async () => { aDevices += 1; return { devices: [] }; },
  } as unknown as LiveSession;
  const b = {
    isConnected: () => true,
    listDevices: async () => ({ devices: [] }),
  } as unknown as LiveSession;
  attachLiveSession(a);
  let switched = false;
  const stop = runtimeStore.subscribe(() => {
    if (switched || !runtimeStore.get().settingsLoading) return;
    switched = true;
    attachLiveSession(b);
    resetRuntime();
  });
  try {
    await refreshSettings();
  } finally {
    stop();
  }
  expect(switched).toBeTrue();
  expect(aDevices).toBe(0);
});

test("a newer settings read started during loading publication retires the outer RPC", async () => {
  let devices = 0;
  let inner: Promise<void> | undefined;
  const current = {
    isConnected: () => true,
    listDevices: async () => {
      devices += 1;
      return { devices: [{ device_id: "CURRENT", label: "now", created_at: 1, self: false, connected: false }] };
    },
  } as unknown as LiveSession;
  attachLiveSession(current);
  let reentered = false;
  const stop = runtimeStore.subscribe(() => {
    if (reentered || !runtimeStore.get().settingsLoading) return;
    reentered = true;
    inner = refreshSettings();
  });
  try {
    await refreshSettings();
    await inner;
  } finally {
    stop();
  }
  expect(reentered).toBeTrue();
  expect(devices).toBe(1);
  expect(runtimeStore.get().settingsLoading).toBeFalse();
  expect(runtimeStore.get().deviceList[0]?.device_id).toBe("CURRENT");
});
