"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import {
  quoteBusinessOrder,
  quoteGuestOrder,
  type Orderability,
  type OrderDraft,
  type OrderQuote,
} from "@/api/orders";
import { parseRetryAfterSeconds } from "@/api/bills";
import { guestOrderErrorInfo } from "@/lib/guestOrderErrors";

type OrderQuoteTarget =
  | { tableCode: string; businessId?: never }
  | { businessId: number; tableCode?: never };

export type UseOrderQuoteOptions = OrderQuoteTarget & {
  draft: OrderDraft;
  enabled?: boolean;
  /** Bypass the edit debounce, for example when opening checkout. */
  immediate?: boolean;
};

/** A dish that stops the order; key is its menu item id. */
type BlockedQuoteLine = { key: string; orderability?: Orderability };

/** The server refuses to price a cart with blocked dishes: 409 plus the list. */
function blockedLinesFromError(error: unknown): BlockedQuoteLine[] {
  const info = guestOrderErrorInfo(error);
  if (info.status !== 409 || info.code !== "item_not_orderable") return [];
  return (info.blockedItems ?? []).map(({ menuItemId, reason }) => ({
    key: menuItemId,
    orderability: { state: reason, orderable: false },
  }));
}

export function useOrderQuote(options: UseOrderQuoteOptions) {
  const { draft, enabled = true, immediate = false } = options;
  const tableCode = "tableCode" in options ? options.tableCode : undefined;
  const businessId = "businessId" in options ? options.businessId : undefined;
  const itemCount = draft.items.length;
  const requestKey = JSON.stringify([
    tableCode ?? null,
    businessId ?? null,
    draft,
  ]);
  const draftRef = useRef(draft);
  draftRef.current = draft;
  const [quoteResult, setQuoteResult] = useState<{
    key: string;
    quote: OrderQuote;
  } | null>(null);
  const [isPending, setIsPending] = useState(false);
  const [errorResult, setErrorResult] = useState<{
    key: string;
    error: unknown;
  } | null>(null);
  const [refreshVersion, setRefreshVersion] = useState(0);
  const requestVersion = useRef(0);
  const handledRefreshVersion = useRef(0);

  const refresh = useCallback(
    () => setRefreshVersion((value) => value + 1),
    [],
  );

  useEffect(() => {
    if (!enabled || itemCount === 0) {
      requestVersion.current += 1;
      setQuoteResult(null);
      setIsPending(false);
      setErrorResult(null);
      return;
    }

    const version = ++requestVersion.current;
    const forceRefresh = refreshVersion !== handledRefreshVersion.current;
    handledRefreshVersion.current = refreshVersion;
    setIsPending(true);
    setErrorResult(null);
    const timer = window.setTimeout(
      async () => {
        try {
          const next =
            tableCode !== undefined
              ? await quoteGuestOrder(tableCode, draftRef.current)
              : await quoteBusinessOrder(
                  businessId as number,
                  draftRef.current,
                );
          if (requestVersion.current === version) {
            setQuoteResult({ key: requestKey, quote: next });
          }
        } catch (nextError) {
          if (requestVersion.current === version) {
            setErrorResult({ key: requestKey, error: nextError });
          }
        } finally {
          if (requestVersion.current === version) setIsPending(false);
        }
      },
      immediate || forceRefresh ? 0 : 250,
    );

    return () => window.clearTimeout(timer);
  }, [
    businessId,
    enabled,
    immediate,
    itemCount,
    refreshVersion,
    requestKey,
    tableCode,
  ]);

  // Nobody has to ask again after a lost connection came back.
  const isConnectionLost =
    errorResult !== null && guestOrderErrorInfo(errorResult.error).isNetwork;
  useEffect(() => {
    if (!isConnectionLost) return;
    window.addEventListener("online", refresh);
    return () => window.removeEventListener("online", refresh);
  }, [isConnectionLost, refresh]);

  // A full restaurant shares one address, so a phone can be told to wait. Ask
  // once more by itself when the server says it may; after that the guest asks.
  const retriedKey = useRef<string | null>(null);
  const busyError =
    errorResult?.key === requestKey &&
    guestOrderErrorInfo(errorResult.error).status === 429
      ? errorResult.error
      : null;
  useEffect(() => {
    if (busyError === null || retriedKey.current === requestKey) return;
    const seconds = Math.min(
      Math.max(parseRetryAfterSeconds(busyError), 1),
      60,
    );
    const timer = window.setTimeout(() => {
      retriedKey.current = requestKey;
      refresh();
    }, seconds * 1000);
    return () => window.clearTimeout(timer);
  }, [busyError, refresh, requestKey]);

  const quote = quoteResult?.key === requestKey ? quoteResult.quote : null;
  const requestError =
    errorResult?.key === requestKey ? errorResult.error : null;
  const refusedLines = requestError ? blockedLinesFromError(requestError) : [];
  const blockedLines: BlockedQuoteLine[] =
    refusedLines.length > 0
      ? refusedLines
      : (quote?.lines.filter(
          (line) => line.orderability?.orderable === false,
        ) ?? []);
  // Blocked dishes are reported through blockedLines, not as a failed quote.
  const error = refusedLines.length > 0 ? null : requestError;
  const isValid =
    quote !== null &&
    !isPending &&
    requestError === null &&
    blockedLines.length === 0;
  return { quote, isPending, error, isValid, blockedLines, refresh };
}
