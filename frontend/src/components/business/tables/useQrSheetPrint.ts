"use client";

// P2-16 "Print all QR codes": one print-ready sheet for every ACTIVE table.
// Uses the saved QR style like the preview (the table's, else the business
// default). The names are printed as text beside the code, not in it. Reuses the existing useIframePrint pattern —
// the only window.print() call lives inside that client-only hook, so this
// module is "use client" and must never be imported by a server component.

import { useCallback, useMemo, useState } from "react";
import { useIframePrint } from "../printers/useIframePrint";
import {
  loadQrLogo,
  qrDataUrlWithLogo,
  resolveQrStyle,
  type SavedQrStyle,
} from "../qrRender";
import { readableSiteAddress } from "./guestAddress";
import { buildQrSheetHtml, type QrSheetCard } from "./qrSheetHtml";

interface QrSheetTable extends SavedQrStyle {
  name: string;
  table_code: string;
  is_active: boolean;
}

interface UseQrSheetPrintArgs {
  businessName: string;
  tables: QrSheetTable[];
  defaults?: SavedQrStyle;
  strings: { scanCaption: string; documentTitle: string; poweredBy: string };
  onError?: (err: unknown) => void;
  /** The sheet reached the print dialog. */
  onPrinted?: () => void;
}

export function useQrSheetPrint({
  businessName,
  tables,
  defaults,
  strings,
  onError,
  onPrinted,
}: UseQrSheetPrintArgs) {
  const { print } = useIframePrint();
  const [printing, setPrinting] = useState(false);

  const activeTables = useMemo(
    () => tables.filter((t) => t.is_active && t.table_code),
    [tables],
  );
  const activeTableCount = activeTables.length;

  /** Every active table, or only the one with `tableCode`. */
  const printAll = useCallback(async (tableCode?: string) => {
    const chosen = tableCode
      ? activeTables.filter((t) => t.table_code === tableCode)
      : activeTables;
    if (printing || chosen.length === 0) return;
    setPrinting(true);
    try {
      // Most tables share the venue's logo: load each one once.
      const logos = new Map<string, ReturnType<typeof loadQrLogo>>();
      const cards: QrSheetCard[] = await Promise.all(
        chosen.map(async (t) => {
          const style = resolveQrStyle(t, defaults);
          if (!logos.has(style.logoUrl)) {
            logos.set(style.logoUrl, loadQrLogo(style.logoUrl));
          }
          return {
            tableName: t.name,
            tableCode: t.table_code,
            font: style.textFont,
            qrDataUrl: await qrDataUrlWithLogo(
              t.table_code,
              style,
              (await logos.get(style.logoUrl)) ?? null,
              512,
            ),
          };
        }),
      );
      await print(
        buildQrSheetHtml(businessName, cards, {
          ...strings,
          siteAddress: readableSiteAddress(),
        }),
      );
      onPrinted?.();
    } catch (err) {
      onError?.(err);
    } finally {
      setPrinting(false);
    }
  }, [
    printing,
    activeTables,
    businessName,
    defaults,
    strings,
    print,
    onError,
    onPrinted,
  ]);

  return { printAll, printing, activeTableCount };
}
