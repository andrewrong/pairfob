import { expect, test } from "bun:test";
import { deleteLegacyAttachmentJournal } from "./attachments-runtime.ts";

test("the old IndexedDB attachment journal is deleted", () => {
  const deleted: string[] = [];
  const g = globalThis as unknown as { indexedDB?: unknown };
  const before = g.indexedDB;
  g.indexedDB = { deleteDatabase: (name: string) => { deleted.push(name); } };
  try {
    deleteLegacyAttachmentJournal();
  } finally {
    g.indexedDB = before;
  }
  expect(deleted).toEqual(["pairfob-attachments-v1"]);
});
