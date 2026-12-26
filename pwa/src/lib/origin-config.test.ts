import { describe, expect, test } from "bun:test";
import { ProtocolError } from "./protocol/client.ts";
import { clientWsURL, clientWsURLForOrigin, loadOriginConfig, originConfigErrorIsRecoverable, parseOriginConfig } from "./origin-config.ts";

describe("origin config", () => {
  test("parses protocol 2 only", () => {
    expect(parseOriginConfig({ protocol: 2, build: "abc", p2p: true })).toEqual({ protocol: 2, build: "abc", p2p: true, releaseCheck: true, telemetry: false });
    expect(parseOriginConfig({ protocol: 2, build: "old" })).toEqual({ protocol: 2, build: "old", p2p: false, releaseCheck: true, telemetry: false });
    expect(() => parseOriginConfig({ protocol: 2, build: "bad", p2p: 1 })).toThrow(ProtocolError);
    expect(() => parseOriginConfig({ protocol: 1, build: "dev" })).toThrow(ProtocolError);
    expect(() => parseOriginConfig({ protocol: 3, build: "x" })).toThrow(ProtocolError);
    expect(() => parseOriginConfig({ protocol: 2 })).toThrow(ProtocolError);
  });

  test("direct gateways explicitly disable hosted release checks and telemetry", () => {
    expect(parseOriginConfig({ protocol: 2, build: "tailnet", p2p: false, release_check: false, telemetry: false }))
      .toEqual({ protocol: 2, build: "tailnet", p2p: false, releaseCheck: false, telemetry: false });
    expect(() => parseOriginConfig({ protocol: 2, build: "bad", telemetry: "no" })).toThrow(ProtocolError);
  });

  test("GET /api/config uses no-store and stores protocol", async () => {
    const calls: string[] = [];
    const config = await loadOriginConfig(async (input, init) => {
      calls.push(`${init?.cache}:${String(input)}`);
      return new Response(JSON.stringify({ protocol: 2, build: "s11", p2p: false }), { status: 200 });
    });
    expect(config).toEqual({ protocol: 2, build: "s11", p2p: false, releaseCheck: true, telemetry: false });
    expect(calls).toEqual(["no-store:/api/config"]);
  });

  test("network failures become bad_relay instead of a generic TypeError", async () => {
    try {
      await loadOriginConfig(async () => {
        throw new TypeError("Failed to fetch");
      });
      throw new Error("expected loadOriginConfig to reject");
    } catch (error) {
      expect(error).toBeInstanceOf(ProtocolError);
      expect((error as ProtocolError).code).toBe("bad_relay");
    }
  });

  test("an unavailable origin status is a recoverable bad_relay, not invalid config", async () => {
    try {
      await loadOriginConfig(async () => new Response("", { status: 503 }));
      throw new Error("expected loadOriginConfig to reject");
    } catch (error) {
      expect(error).toBeInstanceOf(ProtocolError);
      expect((error as ProtocolError).code).toBe("bad_relay");
      expect(originConfigErrorIsRecoverable(error)).toBeTrue();
    }
  });

  test("a malformed body is invalid config and is not recoverable", async () => {
    try {
      await loadOriginConfig(async () => new Response("not json", { status: 200 }));
      throw new Error("expected loadOriginConfig to reject");
    } catch (error) {
      expect(error).toBeInstanceOf(ProtocolError);
      expect((error as ProtocolError).code).toBe("bad_message");
      expect(originConfigErrorIsRecoverable(error)).toBeFalse();
    }
  });

  test("only transport failures and timeouts earn retry eligibility", () => {
    expect(originConfigErrorIsRecoverable(new ProtocolError("bad_relay", "relay"))).toBeTrue();
    expect(originConfigErrorIsRecoverable(new ProtocolError("timeout", "timed out"))).toBeTrue();
    expect(originConfigErrorIsRecoverable(new ProtocolError("bad_message", "shape"))).toBeFalse();
    expect(originConfigErrorIsRecoverable(new ProtocolError("bad_message", "version"))).toBeFalse();
    expect(originConfigErrorIsRecoverable(new TypeError("Failed to fetch"))).toBeFalse();
    expect(originConfigErrorIsRecoverable(null)).toBeFalse();
    expect(originConfigErrorIsRecoverable(undefined)).toBeFalse();
  });

  test("ws URL is /v2/ws with role, daemon_id, and ticket", () => {
    const site = { protocol: "https:", host: "pairfob.com" };
    expect(clientWsURL(2, site)).toBe("wss://pairfob.com/v2/ws?role=client");
    expect(clientWsURL(2, site, { daemonId: "d_0123456789abcdefabcd" })).toBe(
      "wss://pairfob.com/v2/ws?role=client&daemon_id=d_0123456789abcdefabcd",
    );
    expect(
      clientWsURL(2, site, { daemonId: "d_0123456789abcdefabcd", pairTicket: "aa".repeat(16) }),
    ).toBe(`wss://pairfob.com/v2/ws?role=client&daemon_id=d_0123456789abcdefabcd&pair_ticket=${"aa".repeat(16)}`);
    expect(() => clientWsURL(1, site)).toThrow(ProtocolError);
    expect(clientWsURL(2, site)).not.toContain("/v1/ws");
    expect(clientWsURL(2, site, { daemonId: "d_0123456789abcdefabcd" })).not.toContain("pair_loc");
  });

  test("cross-computer WS rejects a domain masquerading as a Tailscale IP", () => {
    const tailnetHost = [100, 64, 1, 2].join(".");
    expect(() => clientWsURLForOrigin(`http://${tailnetHost}.evil.example:18474`, "d_0123456789abcdefabcd")).toThrow(ProtocolError);
    expect(clientWsURLForOrigin(`http://${tailnetHost}:18474`, "d_0123456789abcdefabcd").startsWith(`ws://${tailnetHost}:18474/v2/ws`)).toBeTrue();
  });

  test("ts.net serve origin yields a wss connect URL and direct IPs stay accepted", () => {
    // covers: A5
    const id = "d_0123456789abcdefabcd";
    const tsIP = ["100", "64", "1", "2"].join(".");
    const servePort = String(8000 + 443);
    expect(clientWsURLForOrigin("https://box.example.ts.net", id)).toBe(`wss://box.example.ts.net/v2/ws?role=client&daemon_id=${id}`);
    expect(clientWsURLForOrigin(`https://box.example.ts.net:${servePort}`, id).startsWith(`wss://box.example.ts.net:${servePort}/v2/ws`)).toBeTrue();
    expect(clientWsURLForOrigin(`http://${tsIP}:18474`, id).startsWith(`ws://${tsIP}:18474/v2/ws`)).toBeTrue();
    for (const bad of ["https://example.com", "https://evilts.net", "http://box.example.ts.net", "https://box.example.ts.net/x", `https://u${"@"}box.example.ts.net`]) {
      expect(() => clientWsURLForOrigin(bad, id)).toThrow(ProtocolError);
    }
  });
});
