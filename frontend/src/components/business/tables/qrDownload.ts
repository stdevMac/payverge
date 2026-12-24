import { drawQrCard, type QrStyle } from "../qrRender";

/**
 * Quick-download a table's QR code as a PNG, without going through the
 * detail drawer. Used by the Tables list row's "Download QR" action. The file
 * looks like the preview: same logo, names, font and colors.
 *
 * L3-29: output includes the same "Powered by Payverge" footer as the
 * canvas preview and print sheet (callers pass a translated string).
 */
export interface DownloadTableQROptions {
  style: QrStyle;
  businessName: string;
  tableName: string;
  /** Required branding footer (Root D / L3-29) — already translated. */
  poweredByText: string;
}

export async function downloadTableQR(
  tableCode: string,
  options: DownloadTableQROptions,
  size = 512,
): Promise<void> {
  const canvas = document.createElement("canvas");
  await drawQrCard(canvas, { tableCode, size, ...options });

  const link = document.createElement("a");
  link.download = `${tableCode || "table"}-qr.png`;
  link.href = canvas.toDataURL("image/png");
  document.body.appendChild(link);
  link.click();
  document.body.removeChild(link);
}
