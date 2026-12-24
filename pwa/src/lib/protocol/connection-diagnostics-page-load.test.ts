import { afterEach, describe, expect, spyOn, test } from "bun:test";
import "../../../test-support/boot-dom";
import * as diagnostics from "./connection-diagnostics";

const IOS = "Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko)";
const UA = {
  chromeIOS: `${IOS} CriOS/131.0.6778 Mobile/15E148 Safari/604.1`,
  firefoxIOS: `${IOS} FxiOS/133.0 Mobile/15E148 Safari/605.1.15`,
  edgeIOS: `${IOS} Version/18.0 EdgiOS/131.0.2903 Mobile/15E148 Safari/604.1`,
  safariIOS: `${IOS} Version/18.1 Mobile/15E148 Safari/604.1`,
  chrome: "Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0 Mobile Safari/537.36",
  firefox: "Mozilla/5.0 (X11; Linux x86_64; rv:133.0) Gecko/20100101 Firefox/133.0",
};

type Page = {
  userAgent?: string;
  visibility?: "visible" | "hidden";
  /** iOS Safari's own home-screen flag. */
  homeScreen?: boolean;
  displayStandalone?: boolean;
  navigation?: string;
  prerendering?: boolean;
};

const restores: Array<() => void> = [];

function override(target: object, key: string, value: unknown): void {
  const previous = Object.getOwnPropertyDescriptor(target, key);
  Object.defineProperty(target, key, { configurable: true, value });
  restores.push(() => {
    if (previous) Object.defineProperty(target, key, previous);
    else Reflect.deleteProperty(target, key);
  });
}

function load(page: Page = {}) {
  override(globalThis, "navigator", { userAgent: page.userAgent ?? UA.safariIOS, standalone: page.homeScreen });
  override(globalThis, "matchMedia", (query: string) => ({ matches: query === "(display-mode: standalone)" && !!page.displayStandalone }));
  override(document, "visibilityState", page.visibility ?? "visible");
  override(document, "prerendering", page.prerendering ?? false);
  const entries = spyOn(performance, "getEntriesByType").mockImplementation((type: string) =>
    type === "navigation" && page.navigation ? [{ type: page.navigation } as unknown as PerformanceEntry] : []);
  restores.push(() => entries.mockRestore());
  diagnostics.recordPageLoad();
  return diagnostics.connectionDiagnostics().at(-1) as Record<string, unknown> | undefined;
}

afterEach(() => {
  while (restores.length) restores.pop()!();
});

describe("page_load diagnostic", () => {
  // covers: A5
  test("records visibility, home-screen mode, navigation type and browser", () => {
    expect(load({ userAgent: UA.chromeIOS, visibility: "hidden", navigation: "reload" }))
      .toMatchObject({ event: "page_load", hidden: true, standalone: false, nav_type: "reload", browser: "chrome_ios" });
    expect(load({ homeScreen: true, navigation: "navigate" }))
      .toMatchObject({ event: "page_load", hidden: false, standalone: true, nav_type: "navigate", browser: "safari" });
    expect(load({ displayStandalone: true, navigation: "back_forward" }))
      .toMatchObject({ standalone: true, nav_type: "back_forward" });
  });

  // covers: A5
  test("classifies the navigation", () => {
    expect(load({ navigation: "prerender" })?.nav_type).toBe("prerender");
    expect(load({ navigation: "navigate", prerendering: true })?.nav_type).toBe("prerender");
    expect(load({ navigation: "something_new" })?.nav_type).toBe("other");
    expect(load()?.nav_type).toBe("other");
  });

  // covers: A5
  test("classifies the browser and never keeps the user agent", () => {
    const expected = {
      chromeIOS: "chrome_ios", firefoxIOS: "firefox_ios", edgeIOS: "edge_ios",
      safariIOS: "safari", chrome: "chrome", firefox: "other",
    } as const;
    for (const [name, browser] of Object.entries(expected)) {
      const record = load({ userAgent: UA[name as keyof typeof UA] });
      expect(record?.browser).toBe(browser);
      expect(JSON.stringify(record)).not.toContain("Mozilla");
    }
  });
});
