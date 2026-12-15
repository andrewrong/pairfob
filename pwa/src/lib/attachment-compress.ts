// Shrink a phone screenshot before upload: long edge <= 1568 px, JPEG 0.85.
// Runs on the main thread; the browser pieces sit behind CompressDeps so the
// size rules are testable without a canvas.
export const IMAGE_MAX_EDGE = 1568;
export const JPEG_QUALITY = 0.85;
const ACCEPTED = new Set(["image/jpeg", "image/png", "image/webp"]);

export type DecodedImage = {
  width: number;
  height: number;
  source: CanvasImageSource;
  close?: () => void;
};

export type CompressDeps = {
  decode: (file: Blob) => Promise<DecodedImage>;
  encode: (image: DecodedImage, width: number, height: number, type: "image/jpeg", quality: number) => Promise<Blob | null>;
};

export function isAcceptedImage(file: Blob): boolean {
  return ACCEPTED.has(file.type);
}

async function decodeWithImgElement(file: Blob): Promise<DecodedImage> {
  const url = URL.createObjectURL(file);
  try {
    const img = new Image();
    img.src = url;
    await img.decode();
    return { width: img.naturalWidth, height: img.naturalHeight, source: img };
  } finally {
    URL.revokeObjectURL(url);
  }
}

async function decodeImage(file: Blob): Promise<DecodedImage> {
  try {
    const bitmap = await createImageBitmap(file);
    return { width: bitmap.width, height: bitmap.height, source: bitmap, close: () => bitmap.close() };
  } catch {
    return decodeWithImgElement(file);
  }
}

async function encodeJpeg(image: DecodedImage, width: number, height: number, type: "image/jpeg", quality: number): Promise<Blob | null> {
  const canvas = document.createElement("canvas");
  canvas.width = width;
  canvas.height = height;
  const ctx = canvas.getContext("2d");
  if (!ctx) return null;
  // JPEG has no alpha: paint white under transparent screenshots.
  ctx.fillStyle = "#fff";
  ctx.fillRect(0, 0, width, height);
  ctx.drawImage(image.source, 0, 0, width, height);
  return new Promise((resolve) => canvas.toBlob(resolve, type, quality));
}

const browserDeps: CompressDeps = { decode: decodeImage, encode: encodeJpeg };

function jpegName(name: string): string {
  const dot = name.lastIndexOf(".");
  return `${dot > 0 ? name.slice(0, dot) : name || "image"}.jpg`;
}

/**
 * The file to upload: a JPEG scaled to IMAGE_MAX_EDGE, or the original when
 * the JPEG would not be smaller (or encoding is unavailable).
 */
export async function compressImage(file: File, deps: CompressDeps = browserDeps): Promise<File> {
  if (!isAcceptedImage(file)) throw new Error("只支持 JPEG、PNG、WebP 图片");
  const image = await deps.decode(file);
  try {
    const scale = Math.min(1, IMAGE_MAX_EDGE / Math.max(image.width, image.height));
    const width = Math.max(1, Math.round(image.width * scale));
    const height = Math.max(1, Math.round(image.height * scale));
    const blob = await deps.encode(image, width, height, "image/jpeg", JPEG_QUALITY);
    if (!blob || blob.size === 0 || blob.size >= file.size) return file;
    return new File([blob], jpegName(file.name), { type: "image/jpeg" });
  } finally {
    image.close?.();
  }
}
