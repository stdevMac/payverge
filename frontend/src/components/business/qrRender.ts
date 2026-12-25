/* eslint-disable no-restricted-syntax -- Canvas 2D API and QRCode library require hex color strings; not Tailwind classes */
import QRCode from "qrcode";
import { guestTableUrl } from "./tables/guestAddress";

/** The saved QR style of a table, or the venue's default style. */
export interface SavedQrStyle {
  qr_logo_url?: string;
  qr_foreground_color?: string;
  qr_background_color?: string;
  qr_logo_size?: number;
  qr_show_business_name?: boolean;
  /** Kept for the API. The name is always drawn, see resolveQrStyle. */
  qr_show_table_name?: boolean;
  qr_text_font?: string;
}

export interface QrStyle {
  logoUrl: string;
  foregroundColor: string;
  backgroundColor: string;
  logoSize: number;
  showBusinessName: boolean;
  showTableName: boolean;
  textFont: string;
}

/** The table's own style, then the venue's, then plain black on white. */
export function resolveQrStyle(
  table: SavedQrStyle,
  defaults: SavedQrStyle = {},
): QrStyle {
  return {
    logoUrl: table.qr_logo_url ?? defaults.qr_logo_url ?? "",
    foregroundColor:
      table.qr_foreground_color || defaults.qr_foreground_color || "#000000",
    backgroundColor:
      table.qr_background_color || defaults.qr_background_color || "#FFFFFF",
    logoSize: table.qr_logo_size || defaults.qr_logo_size || 20,
    showBusinessName:
      table.qr_show_business_name ?? defaults.qr_show_business_name ?? false,
    // A code without its table's name can end up on the wrong table.
    showTableName: true,
    textFont: table.qr_text_font || defaults.qr_text_font || "Verdana",
  };
}

/**
 * Logo width in percent of the code, quiet zone included. The logo hides part
 * of the code. Level H repairs up to 30% of the damage at best, and a camera
 * needs some of that for glare and dirt, so a bigger logo is drawn at the
 * maximum. Styles saved with up to 30% exist.
 */
export const MIN_QR_LOGO_SIZE = 10;
export const MAX_QR_LOGO_SIZE = 22;

export const clampQrLogoSize = (size: number): number =>
  Math.min(MAX_QR_LOGO_SIZE, Math.max(MIN_QR_LOGO_SIZE, size));

type QrLook = Pick<QrStyle, "logoUrl" | "foregroundColor" | "backgroundColor">;

/** The code alone, as a PNG data URL. */
function qrDataUrl(
  tableCode: string,
  style: QrLook,
  width: number,
): Promise<string> {
  return QRCode.toDataURL(guestTableUrl(tableCode), {
    width,
    // Scanners need four modules of empty space around the code.
    margin: 4,
    errorCorrectionLevel: style.logoUrl ? "H" : "M",
    color: { dark: style.foregroundColor, light: style.backgroundColor },
  });
}

function loadImage(src: string, crossOrigin?: string): Promise<HTMLImageElement> {
  return new Promise((resolve, reject) => {
    const image = new Image();
    if (crossOrigin) image.crossOrigin = crossOrigin;
    image.onload = () => resolve(image);
    image.onerror = () => reject(new Error("QR image decode failed"));
    image.src = src;
  });
}

const LOGO_TIMEOUT_MS = 10_000;

/** The logo, or null when it cannot be used: the code works without it. */
export async function loadQrLogo(
  url: string,
): Promise<HTMLImageElement | null> {
  if (!url) return null;
  let timer: ReturnType<typeof setTimeout> | undefined;
  try {
    return await Promise.race([
      loadImage(url, "anonymous"),
      new Promise<null>((resolve) => {
        timer = setTimeout(() => resolve(null), LOGO_TIMEOUT_MS);
      }),
    ]);
  } catch {
    return null;
  } finally {
    clearTimeout(timer);
  }
}

/** Draws the logo on a plate in the middle of a code of `size` at (x, y). */
function drawQrLogo(
  ctx: CanvasRenderingContext2D,
  logo: HTMLImageElement,
  style: Pick<QrStyle, "backgroundColor" | "logoSize">,
  x: number,
  y: number,
  size: number,
): void {
  const width = (size * clampQrLogoSize(style.logoSize)) / 100;
  const plate = width * 1.1;
  ctx.fillStyle = style.backgroundColor;
  ctx.fillRect(x + (size - plate) / 2, y + (size - plate) / 2, plate, plate);
  ctx.drawImage(
    logo,
    x + (size - width) / 2,
    y + (size - width) / 2,
    width,
    width,
  );
}

/** The code with its logo and no text, as a PNG data URL. */
export async function qrDataUrlWithLogo(
  tableCode: string,
  style: QrStyle,
  logo: HTMLImageElement | null,
  size: number,
): Promise<string> {
  const plain = await qrDataUrl(tableCode, style, size);
  if (!logo) return plain;
  const canvas = document.createElement("canvas");
  canvas.width = size;
  canvas.height = size;
  const ctx = canvas.getContext("2d");
  if (!ctx) return plain;
  ctx.drawImage(await loadImage(plain), 0, 0, size, size);
  drawQrLogo(ctx, logo, style, 0, 0, size);
  return canvas.toDataURL("image/png");
}

interface QrCard {
  tableCode: string;
  businessName: string;
  tableName: string;
  /** Translated branding footer. */
  poweredByText: string;
  style: QrStyle;
  /** Width of the code in pixels. */
  size: number;
}

/**
 * Draws the code with its names above, the footer below and the logo. Used by
 * the preview and by the downloaded file, so both look the same.
 */
export async function drawQrCard(
  canvas: HTMLCanvasElement,
  { tableCode, businessName, tableName, poweredByText, style, size }: QrCard,
  {
    isCancelled = () => false,
    onCodeDrawn,
  }: { isCancelled?: () => boolean; onCodeDrawn?: () => void } = {},
): Promise<void> {
  const ctx = canvas.getContext("2d");
  if (!ctx) throw new Error("Could not create canvas for QR code");
  const header = [
    style.showBusinessName ? businessName : "",
    style.showTableName ? tableName : "",
  ]
    .filter(Boolean)
    .join(" - ");

  // The layout is designed for a code of 300 pixels.
  const scale = size / 300;
  const padding = 20 * scale;
  const top =
    (style.showBusinessName || style.showTableName ? 40 : 10) * scale;
  canvas.width = size + padding * 2;
  canvas.height = size + top + 30 * scale + padding * 2;
  ctx.fillStyle = style.backgroundColor;
  ctx.fillRect(0, 0, canvas.width, canvas.height);

  const logoLoading = loadQrLogo(style.logoUrl);
  const code = await loadImage(await qrDataUrl(tableCode, style, size));
  if (isCancelled()) return;
  ctx.drawImage(code, padding, top, size, size);

  // Text is in the code's own color, so it stays legible on any background.
  const maxTextWidth = canvas.width - padding;
  ctx.fillStyle = style.foregroundColor;
  ctx.textAlign = "center";
  if (header) {
    ctx.font = `bold ${16 * scale}px ${style.textFont}`;
    ctx.fillText(header, canvas.width / 2, 28 * scale, maxTextWidth);
  }
  ctx.font = `600 ${13 * scale}px ${style.textFont}`;
  ctx.fillText(
    poweredByText,
    canvas.width / 2,
    top + size + 22 * scale,
    maxTextWidth,
  );
  onCodeDrawn?.();

  const logo = await logoLoading;
  if (logo && !isCancelled()) {
    drawQrLogo(ctx, logo, style, padding, top, size);
  }
}
