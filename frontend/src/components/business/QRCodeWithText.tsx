/* eslint-disable no-restricted-syntax -- the canvas and the qrcode library require hex color strings; not Tailwind classes */
import { useEffect, useRef } from "react";
import { drawQrCard } from "./qrRender";

interface QRCodeWithTextProps {
  tableCode: string;
  businessName?: string;
  tableName?: string;
  showBusinessName?: boolean;
  showTableName?: boolean;
  logoUrl?: string;
  foregroundColor?: string;
  backgroundColor?: string;
  logoSize?: number;
  size?: number;
  textFont?: string;
  /** Required branding footer — callers must pass a translated string (Root D / L3-29). */
  poweredByText: string;
  // Accessible label for the rendered QR canvas. Canvas has no intrinsic
  // text, so screen readers need this to announce what the image is.
  ariaLabel?: string;
  // Fired only after the QR image has decoded and been drawn to the canvas.
  // Callers must not treat mounting an empty/failed canvas as a real preview.
  onRendered?: () => void;
}

export default function QRCodeWithText({
  tableCode,
  businessName = "",
  tableName = "",
  showBusinessName = false,
  showTableName = false,
  logoUrl,
  foregroundColor = "#000000",
  backgroundColor = "#FFFFFF",
  logoSize = 20,
  size = 300,
  textFont = "Verdana",
  poweredByText,
  ariaLabel,
  onRendered,
}: QRCodeWithTextProps) {
  const canvasRef = useRef<HTMLCanvasElement>(null);

  useEffect(() => {
    if (!canvasRef.current) return;

    let cancelled = false;
    drawQrCard(
      canvasRef.current,
      {
        tableCode,
        businessName,
        tableName,
        poweredByText,
        size,
        style: {
          logoUrl: logoUrl ?? "",
          foregroundColor,
          backgroundColor,
          logoSize,
          showBusinessName,
          showTableName,
          textFont,
        },
      },
      { isCancelled: () => cancelled, onCodeDrawn: onRendered },
    ).catch((error) => {
      if (!cancelled) console.error("QR Code generation error:", error);
    });

    return () => {
      cancelled = true;
    };
  }, [
    tableCode,
    businessName,
    tableName,
    showBusinessName,
    showTableName,
    logoUrl,
    foregroundColor,
    backgroundColor,
    logoSize,
    size,
    textFont,
    poweredByText,
    onRendered,
  ]);

  return (
    <canvas
      ref={canvasRef}
      role="img"
      aria-label={ariaLabel || `QR code for ${tableName || tableCode}`}
      className="max-w-full h-auto"
    />
  );
}
