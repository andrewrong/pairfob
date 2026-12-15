import { describe, expect, test } from "bun:test";
import { compressImage, type CompressDeps } from "./attachment-compress.ts";

type EncodeCall = { width: number; height: number; type: string; quality: number };

function fakeDeps(size: { width: number; height: number }, encodedBytes: number): { deps: CompressDeps; calls: EncodeCall[] } {
  const calls: EncodeCall[] = [];
  const deps: CompressDeps = {
    decode: async () => ({ width: size.width, height: size.height, source: {} as CanvasImageSource, close: () => undefined }),
    encode: async (_image, width, height, type, quality) => {
      calls.push({ width, height, type, quality });
      return new Blob([new Uint8Array(encodedBytes)], { type });
    },
  };
  return { deps, calls };
}

const shot = (bytes: number, name = "IMG_0001.PNG", type = "image/png") =>
  new File([new Uint8Array(bytes)], name, { type });

describe("compressImage", () => {
  test("scales a large image so the long edge is 1568 and encodes JPEG at 0.85", async () => {
    // covers: A1
    const { deps, calls } = fakeDeps({ width: 1170, height: 2532 }, 400_000);
    const out = await compressImage(shot(4_000_000), deps);
    expect(calls).toEqual([{ width: 725, height: 1568, type: "image/jpeg", quality: 0.85 }]);
    expect(out.type).toBe("image/jpeg");
    expect(out.name).toBe("IMG_0001.jpg");
    expect(out.size).toBe(400_000);
  });

  test("scales a wide image on its width", async () => {
    // covers: A1
    const { deps, calls } = fakeDeps({ width: 3136, height: 1000 }, 100_000);
    await compressImage(shot(2_000_000), deps);
    expect(calls[0]).toMatchObject({ width: 1568, height: 500 });
  });

  test("never enlarges a smaller image", async () => {
    // covers: A1
    const { deps, calls } = fakeDeps({ width: 800, height: 600 }, 50_000);
    await compressImage(shot(900_000), deps);
    expect(calls[0]).toMatchObject({ width: 800, height: 600 });
  });

  test("keeps the original when the JPEG is not smaller", async () => {
    // covers: A1
    const { deps } = fakeDeps({ width: 400, height: 300 }, 90_000);
    const original = shot(60_000, "small.png");
    const out = await compressImage(original, deps);
    expect(out).toBe(original);
  });

  test("rejects a type other than jpeg, png or webp", async () => {
    // covers: A1
    const { deps } = fakeDeps({ width: 10, height: 10 }, 10);
    await expect(compressImage(shot(100, "a.gif", "image/gif"), deps)).rejects.toThrow();
  });
});
