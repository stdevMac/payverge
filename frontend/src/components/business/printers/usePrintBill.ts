"use client";

import { useCallback, useRef } from "react";
import toast from "react-hot-toast";

import { createBillPrintJob } from "@/api/print";
import { useIframePrint } from "./useIframePrint";

/** Longer than the gap in a double click, for a print that ends at once. */
const REPEAT_PRESS_MS = 1000;

/**
 * Prints a bill, or the receipt of a paid one. With a bill printer the ticket
 * goes to its station, which is the only place that prints it: printing here
 * too would make a second copy. Without one, this browser prints it.
 */
export function usePrintBill(
  businessId: number | undefined,
  locale: string,
  tString: (key: string) => string,
) {
  const { print } = useIframePrint();
  const busy = useRef(false);
  const last = useRef({ billId: 0, at: 0 });

  return useCallback(
    async (billId: number) => {
      // A second press must not print a second copy.
      if (!businessId || busy.current) return;
      const { billId: lastBill, at } = last.current;
      if (lastBill === billId && Date.now() - at < REPEAT_PRESS_MS) return;
      busy.current = true;
      try {
        const result = await createBillPrintJob(businessId, billId, locale);
        if ("browser_html" in result) {
          await print(result.browser_html);
        } else {
          // Without payload_html the server tries again by itself.
          toast.success(tString("print.queued"));
        }
        last.current = { billId, at: Date.now() };
      } catch (e) {
        toast.error(
          tString("print.failed").replace("{message}", (e as Error).message),
        );
      } finally {
        busy.current = false;
      }
    },
    [businessId, locale, print, tString],
  );
}
