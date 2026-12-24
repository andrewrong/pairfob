import { expect, test } from "bun:test";

// The scenario replaces the socket, clock and page state; Bun keeps those for the
// whole process, so it runs on its own.
// covers: A4
test("diagnostics are reported after the first connect and after each reconnect", async () => {
  const target = new URL("../../../test-support/diagnostics-report-reconnect-isolated.test.ts", import.meta.url);
  const child = Bun.spawn(["bun", "test", target.pathname], { stdout: "pipe", stderr: "pipe" });
  const [stdout, stderr, code] = await Promise.all([
    new Response(child.stdout).text(), new Response(child.stderr).text(), child.exited,
  ]);
  if (code !== 0) throw new Error(`${stdout}\n${stderr}`);
  expect(stderr).toContain("1 pass");
}, 15_000);
