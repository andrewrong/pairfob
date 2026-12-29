import { expect, test } from "bun:test";
import "./distinct-id-seeds";
import { runPhone, type Report } from "./diagnostics-report-phone";

/** The daemon's test reads the same file: what the phone sends is what it must accept. */
const SAMPLE = new URL("../../internal/daemon/testdata/connection-diagnostics-report.json", import.meta.url);
const SAMPLE_START = 1_800_000_000_000;

/** Fix the values that come from clocks; every field name and every other value stays as sent. */
function fixTimes({ records }: Report): Report {
  // The two ids are numbered apart: their clock-seeded values may or may not collide.
  const numbering = () => {
    const ids = new Map<number, number>();
    return (id: number) => ids.get(id) ?? ids.set(id, ids.size + 1).get(id)!;
  };
  const connect = numbering();
  const recovery = numbering();
  return {
    records: records.map((record, index) => ({
      ...record,
      at: SAMPLE_START + index,
      ...(record.connect_id === undefined ? {} : { connect_id: connect(record.connect_id) }),
      ...(record.recovery_id === undefined ? {} : { recovery_id: recovery(record.recovery_id) }),
      ...(record.elapsed_ms === undefined ? {} : { elapsed_ms: 0 }),
      ...(record.recovery_elapsed_ms === undefined ? {} : { recovery_elapsed_ms: 0 }),
      ...(record.pong_wait_ms === undefined ? {} : { pong_wait_ms: 0 }),
    })),
  };
}

// covers: A3
// covers: A1
test("the params on the wire are the shared sample", async () => {
  // The first report is refused, so the one after the reconnect carries the whole
  // page: its load, the connect, the refusal, the lost socket and the recovery.
  const reports = await runPhone((nth) => nth === 1
    ? { ok: false, error: { code: "invalid_argument", message: "invalid diagnostics params: invalid_at" } }
    : { ok: true, result: {} });
  expect(fixTimes(reports[1]!)).toEqual(await Bun.file(SAMPLE).json());
});
