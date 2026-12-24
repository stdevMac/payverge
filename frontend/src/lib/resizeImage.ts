const MAX_EDGE = 2000;
const QUALITY = 0.85;

/** Formats every upload endpoint takes. Anything else is converted to JPEG. */
const KEEPS_FORMAT = new Set(["image/jpeg", "image/png", "image/webp"]);

type Decoded = { source: CanvasImageSource; width: number; height: number; release: () => void };

async function decode(file: File): Promise<Decoded> {
  if (typeof createImageBitmap === "function") {
    try {
      // Phones store the picture sideways and note the rotation next to it.
      const bitmap = await createImageBitmap(file, { imageOrientation: "from-image" });
      return {
        source: bitmap,
        width: bitmap.width,
        height: bitmap.height,
        release: () => bitmap.close(),
      };
    } catch {
      // Safari can show formats here that createImageBitmap refuses.
    }
  }
  const url = URL.createObjectURL(file);
  const release = () => URL.revokeObjectURL(url);
  try {
    const image = new Image();
    await new Promise<void>((resolve, reject) => {
      image.onload = () => resolve();
      image.onerror = () => reject(new Error("unreadable image"));
      image.src = url;
    });
    return { source: image, width: image.naturalWidth, height: image.naturalHeight, release };
  } catch (error) {
    release();
    throw error;
  }
}

const toBlob = (canvas: HTMLCanvasElement, type: string) =>
  new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, type, QUALITY));

const EXTENSIONS: Record<string, string> = {
  "image/jpeg": "jpg",
  "image/png": "png",
  "image/webp": "webp",
};

/**
 * A phone photo at a size worth uploading: at most 2000 px on its long side,
 * upright. Returns the file unchanged when it is already small, or when the
 * browser cannot read it; the caller still checks type and size afterwards.
 */
export async function shrinkImage(file: File, maxBytes: number): Promise<File> {
  // A canvas would keep only the first frame.
  if (!file.type.startsWith("image/") || file.type === "image/gif") return file;
  let picture: Decoded | null = null;
  try {
    const canvas = document.createElement("canvas");
    const context = canvas.getContext("2d");
    if (!context) return file;
    picture = await decode(file);
    const { source, width, height } = picture;
    if (!width || !height) return file;
    const scale = Math.min(1, MAX_EDGE / Math.max(width, height));
    if (scale === 1 && file.size <= maxBytes && KEEPS_FORMAT.has(file.type)) return file;

    canvas.width = Math.round(width * scale);
    canvas.height = Math.round(height * scale);
    // PNG and WebP can be transparent, which JPEG would turn black.
    const type = file.type === "image/png" || file.type === "image/webp" ? "image/webp" : "image/jpeg";
    context.drawImage(source, 0, 0, canvas.width, canvas.height);
    let blob = await toBlob(canvas, type);
    if (!blob || blob.size > maxBytes) {
      context.globalCompositeOperation = "destination-over";
      context.fillStyle = "white";
      context.fillRect(0, 0, canvas.width, canvas.height);
      blob = (await toBlob(canvas, "image/jpeg")) ?? blob;
    }
    const extension = blob && EXTENSIONS[blob.type];
    if (!blob || !extension) return file;
    if (blob.size >= file.size && file.size <= maxBytes && KEEPS_FORMAT.has(file.type)) return file;
    const name = file.name.replace(/\.[^.]*$/, "") || "photo";
    return new File([blob], `${name}.${extension}`, { type: blob.type });
  } catch {
    return file;
  } finally {
    picture?.release();
  }
}
