import { describe, expect, test } from "bun:test";

const worker = await Bun.file(new URL("../public/sw.js", import.meta.url)).text();

type ShellStrategy = (
  event: { waitUntil: (promise: Promise<unknown>) => void },
  request: Request,
  fallback: string,
) => Promise<Response>;

function loadShellStrategy(options: {
  cached: Response;
  fetchImpl: () => Promise<Response>;
  setTimer?: (callback: () => void) => number;
  addAll?: () => Promise<void>;
  put?: () => Promise<void>;
}): ShellStrategy {
  const scope = { location: { origin: "https://pairfob.com" }, addEventListener: () => undefined };
  const caches = {
    match: async () => options.cached,
    open: async () => ({ addAll: options.addAll || (async () => undefined), put: options.put || (async () => undefined), match: async () => options.cached }),
    keys: async () => [],
    delete: async () => true,
  };
  const setTimer = options.setTimer || (() => 1);
  return new Function(
    "self",
    "caches",
    "fetch",
    "setTimeout",
    "clearTimeout",
    `${worker}\nreturn shellNetworkFirst;`,
  )(scope, caches, options.fetchImpl, setTimer, () => undefined) as ShellStrategy;
}

describe("service worker", () => {
  test("does not handle push or notification events", () => {
    expect(worker).not.toContain('addEventListener("push"');
    expect(worker).not.toContain('addEventListener("notificationclick"');
    expect(worker).not.toContain("showNotification");
  });

  test("serves the repeat-load shell immediately and caches immutable assets first", () => {
    expect(worker).toContain('const CACHE = "pairfob-shell-v9"');
    expect(worker).toContain("precacheShell()");
    expect(worker).toContain("shellAssetPaths(html)");
    expect(worker).toContain('request.mode === "navigate"');
    expect(worker).toContain("shellNetworkFirst(event, request, fallback)");
    expect(worker).toContain("SHELL_NETWORK_GRACE_MS = 750");
    expect(worker).toContain('url.pathname.startsWith("/assets/")');
    expect(worker).toContain("cacheFirst(request)");
    expect(worker).toContain("cacheShellResponse(request, response)");
    expect(worker).toContain('url.pathname.startsWith("/api/")');
    expect(worker).toContain('url.pathname === "/doc" || url.pathname.startsWith("/doc/")');
  });

  test("uses a fresh shell on a healthy network", async () => {
    const strategy = loadShellStrategy({
      cached: new Response("cached"),
      fetchImpl: async () => new Response("fresh"),
    });
    const response = await strategy({ waitUntil: () => undefined }, new Request("https://pairfob.com/pair"), "/pair");
    expect(await response.text()).toBe("fresh");
  });

  test("falls back to the cached shell after the mobile grace period", async () => {
    let backgrounded = false;
    const strategy = loadShellStrategy({
      cached: new Response("cached"),
      fetchImpl: () => new Promise<Response>(() => undefined),
      setTimer: (callback) => { callback(); return 1; },
    });
    const response = await strategy({ waitUntil: () => { backgrounded = true; } }, new Request("https://pairfob.com/pair"), "/pair");
    expect(await response.text()).toBe("cached");
    expect(backgrounded).toBeTrue();
  });

  // covers: A5
  // After a release the new bundle takes longer than the grace period to
  // download. The page that has already arrived must still be the one that runs.
  test("a fresh shell is not held back by the download of its assets", async () => {
    let stored = false;
    const strategy = loadShellStrategy({
      cached: new Response("cached"),
      fetchImpl: async () => {
        const response = new Response('<script src="/assets/index-new.js"></script>');
        Object.defineProperty(response, "type", { value: "basic" });
        return response;
      },
      addAll: () => new Promise<void>(() => undefined),
      put: async () => { stored = true; },
      // The grace period ends on a later task, after the network has answered.
      setTimer: (callback) => { setTimeout(callback, 0); return 1; },
    });
    const response = await strategy({ waitUntil: () => undefined }, new Request("https://pairfob.com/"), "/");
    expect(await response.text()).toContain("index-new.js");
    // Offline loads still never see a shell whose assets are not cached.
    expect(stored).toBeFalse();
  });

  test("keeps the working cache when shell revalidation returns an error", async () => {
    const strategy = loadShellStrategy({
      cached: new Response("cached"),
      fetchImpl: async () => new Response("temporary failure", { status: 503 }),
    });
    const response = await strategy({ waitUntil: () => undefined }, new Request("https://pairfob.com/pair"), "/pair");
    expect(await response.text()).toBe("cached");
  });
});

test("release metadata bypasses offline cache fallback", () => {
  let handler: ((event: unknown) => void) | undefined;
  const scope = {location:{origin:"https://pairfob.com"},addEventListener:(name:string,fn:(event:unknown)=>void)=>{if(name==="fetch")handler=fn}};
  new Function("self", worker)(scope);
  let intercepted=false;
  handler!({request:new Request("https://pairfob.com/dl/VERSION"),respondWith:()=>{intercepted=true}});
  expect(intercepted).toBeFalse();
});
