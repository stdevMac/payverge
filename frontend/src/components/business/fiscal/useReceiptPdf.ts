"use client";

import { useCallback, useRef, useState } from "react";
import toast from "react-hot-toast";
import { fiscalApi } from "@/api/fiscal";

type PdfReceipt = { id: number; receipt_number?: string | null };

/** How long the print frame and its object URL outlive the print call. */
const PRINT_FRAME_TTL_MS = 60_000;
/** A browser that cannot show the PDF never fires the frame's load event. */
const PRINT_LOAD_TIMEOUT_MS = 15_000;

function saveBlob(blob: Blob, filename: string) {
  const url = URL.createObjectURL(blob);
  const link = document.createElement("a");
  link.href = url;
  link.download = filename;
  document.body.appendChild(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), 0);
}

/**
 * Prints from a hidden same-origin frame. The PDF viewer is only ready once the
 * frame has loaded, so print() waits for that instead of a fixed delay.
 */
function printBlob(blob: Blob): Promise<void> {
  return new Promise((resolve, reject) => {
    // Without a built-in viewer the frame would download the file instead.
    if (navigator.pdfViewerEnabled === false) {
      reject(new Error("no built-in PDF viewer"));
      return;
    }
    const url = URL.createObjectURL(blob);
    const frame = document.createElement("iframe");
    frame.setAttribute("data-print-hidden", "true");
    frame.setAttribute("aria-hidden", "true");
    Object.assign(frame.style, {
      position: "fixed",
      right: "0",
      bottom: "0",
      width: "0",
      height: "0",
      border: "0",
    });
    const dispose = () => {
      frame.remove();
      URL.revokeObjectURL(url);
    };
    const loadTimeout = setTimeout(() => {
      dispose();
      reject(new Error("PDF frame did not load"));
    }, PRINT_LOAD_TIMEOUT_MS);
    frame.addEventListener(
      "load",
      () => {
        clearTimeout(loadTimeout);
        try {
          const printWindow = frame.contentWindow;
          if (!printWindow) throw new Error("print frame unavailable");
          printWindow.focus();
          printWindow.print();
          // Removing the frame while the print dialog is open cancels it.
          setTimeout(dispose, PRINT_FRAME_TTL_MS);
          resolve();
        } catch (error) {
          dispose();
          reject(error);
        }
      },
      { once: true },
    );
    frame.src = url;
    document.body.appendChild(frame);
  });
}

/**
 * Download and print for an issued invoice PDF. The file sits in protected
 * storage, so it is always read through the authorised endpoint: the
 * `pdf_path` on a receipt only says that a PDF exists.
 */
export function useReceiptPdf(
  businessId: number | string,
  messages: { downloadFailed: string; printFailed: string },
) {
  const [busy, setBusy] = useState(false);
  const busyRef = useRef(false);
  const { downloadFailed, printFailed } = messages;

  const run = useCallback(
    async (
      receipt: PdfReceipt,
      handle: (blob: Blob) => void | Promise<void>,
      failure: string,
    ) => {
      if (busyRef.current) return;
      busyRef.current = true;
      setBusy(true);
      try {
        await handle(await fiscalApi.getReceiptPdf(businessId, receipt.id));
      } catch {
        toast.error(failure);
      } finally {
        busyRef.current = false;
        setBusy(false);
      }
    },
    [businessId],
  );

  const download = useCallback(
    (receipt: PdfReceipt) =>
      run(
        receipt,
        (blob) =>
          saveBlob(
            blob,
            `invoice-${(receipt.receipt_number || String(receipt.id)).replace(/[^\w.-]+/g, "-")}.pdf`,
          ),
        downloadFailed,
      ),
    [run, downloadFailed],
  );

  const print = useCallback(
    (receipt: PdfReceipt) => run(receipt, printBlob, printFailed),
    [run, printFailed],
  );

  return { download, print, busy };
}
