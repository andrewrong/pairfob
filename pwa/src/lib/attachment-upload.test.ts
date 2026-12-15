import { describe, expect, test } from "bun:test";
import { ProtocolError } from "./protocol/errors.ts";
import type { UploadBeginInput, UploadState, UploadWriteInput } from "./protocol/attachments.ts";
import type { LiveSession } from "./protocol/session-types.ts";
import { uploadFile } from "./attachment-upload.ts";

const CHUNK = 131_072;

function fakeSession(opts: { failWriteAt?: number } = {}) {
  const log: string[] = [];
  const writes: UploadWriteInput[] = [];
  let begin: UploadBeginInput | undefined;
  let inFlight = 0;
  let maxInFlight = 0;
  const state = (s: "uploading" | "committed", offset: number): UploadState => {
    const base = { upload_id: begin!.upload_id, offset, size: begin!.size, sha256: begin!.sha256, chunk_bytes: CHUNK };
    return s === "uploading"
      ? { ...base, state: "uploading" }
      : { ...base, state: "committed", path: "/repo/.pairfob/attachments/x/shot.jpg", relative_path: ".pairfob/attachments/x/shot.jpg", name: begin!.name, mime: begin!.mime };
  };
  const session = {
    supportsUploadV2: () => true,
    workspaceUploadBeginV2: async (input: UploadBeginInput) => { log.push("begin"); begin = input; return state("uploading", 0); },
    workspaceUploadWriteV2: async (input: UploadWriteInput) => {
      log.push("write");
      inFlight += 1;
      maxInFlight = Math.max(maxInFlight, inFlight);
      await Promise.resolve();
      inFlight -= 1;
      if (opts.failWriteAt === writes.length) throw new ProtocolError("disconnected", "连接已断开");
      writes.push(input);
      const end = Math.min(input.offset + atob(input.data_b64).length, begin!.size);
      return state("uploading", end);
    },
    workspaceUploadCommitV2: async () => { log.push("commit"); return state("committed", begin!.size); },
  } as unknown as LiveSession;
  return { session, log, writes, begins: () => begin, maxInFlight: () => maxInFlight };
}

const jpeg = (bytes: number) => new File([new Uint8Array(bytes).fill(7)], "shot.jpg", { type: "image/jpeg" });

describe("uploadFile", () => {
  test("calls Begin, then Write one chunk at a time, then Commit, and returns the path", async () => {
    // covers: A2
    const fake = fakeSession();
    const size = CHUNK * 2 + 10;
    const progress: number[] = [];
    const out = await uploadFile(fake.session, "pane-1", jpeg(size), { onProgress: (sent) => progress.push(sent) });
    expect(fake.log).toEqual(["begin", "write", "write", "write", "commit"]);
    expect(fake.maxInFlight()).toBe(1);
    expect(fake.writes.map((w) => w.offset)).toEqual([0, CHUNK, CHUNK * 2]);
    expect(fake.writes.every((w) => w.pane_id === "pane-1")).toBe(true);
    expect(progress.at(-1)).toBe(size);
    expect(out.path).toBe("/repo/.pairfob/attachments/x/shot.jpg");
  });

  test("Begin carries the SHA-256 of the bytes", async () => {
    // covers: A2
    const fake = fakeSession();
    await uploadFile(fake.session, "pane-1", new File(["abc"], "a.png", { type: "image/png" }));
    const begin = fake.begins()!;
    expect(begin.sha256).toBe("ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad");
    expect(begin.size).toBe(3);
    expect(begin.mime).toBe("image/png");
  });

  test("a failed Write surfaces the error and a second call starts over with a new Begin", async () => {
    // covers: A3
    const fake = fakeSession({ failWriteAt: 1 });
    await expect(uploadFile(fake.session, "p", jpeg(CHUNK * 2))).rejects.toThrow("连接已断开");
    const firstId = fake.begins()!.upload_id;
    const retry = fakeSession();
    await uploadFile(retry.session, "p", jpeg(CHUNK * 2));
    expect(retry.log[0]).toBe("begin");
    expect(retry.begins()!.upload_id).not.toBe(firstId);
  });

  test("refuses a computer without V2 uploads before sending anything", async () => {
    // covers: A2
    const fake = fakeSession();
    (fake.session as unknown as { supportsUploadV2: () => boolean }).supportsUploadV2 = () => false;
    await expect(uploadFile(fake.session, "p", jpeg(10))).rejects.toThrow();
    expect(fake.log).toEqual([]);
  });
});
