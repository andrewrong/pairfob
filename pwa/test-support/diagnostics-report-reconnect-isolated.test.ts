import { expect, test } from "bun:test";
import { runPhone } from "./diagnostics-report-phone";
import { connectionDiagnostics } from "../src/lib/protocol/connection-diagnostics";

const outcomes = (records: { event: string; code?: string }[]) =>
  records.filter((record) => record.event === "diag_report").map((record) => record.code);

// covers: A4
test("each established session reports once, and the outcome is recorded and carried on", async () => {
  const reports = await runPhone((nth) => nth === 1
    ? { ok: true, result: {} }
    : { ok: false, error: { code: "invalid_argument", message: "invalid diagnostics params: invalid_at" } });
  expect(reports).toHaveLength(2);
  const [first, second] = reports;
  expect(first!.records.map((record) => record.event)).toContain("page_load");
  expect(outcomes(first!.records)).toEqual([]);
  // The reconnected session sends only what is new, the first outcome included.
  const sentFirst = first!.records.at(-1)!.at;
  expect(second!.records.every((record) => record.at > sentFirst)).toBeTrue();
  expect(second!.records.map((record) => record.event)).toContain("disconnect");
  expect(outcomes(second!.records)).toEqual(["ok"]);
  expect(outcomes(connectionDiagnostics())).toEqual(["ok", "invalid_argument"]);
});
