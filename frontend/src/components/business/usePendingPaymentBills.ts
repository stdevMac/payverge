import { useCallback, useEffect, useRef, useState } from "react";

import { useSSEEvents, type SSEEvent } from "@/hooks/useSSEEvents";
import { isActiveBillStatus } from "@/api/bills";

// A guest-initiated payment (payment.pending) that is never confirmed — an
// abandoned crypto/alternative-payment flow — must not leave a stale "awaiting
// confirmation" badge forever. Drop it after this window; a real confirmation
// clears it sooner via payment.received / a paid bill.updated.
const PENDING_TTL_MS = 10 * 60 * 1000;
// Staff cannot confirm a request after this, and no event announces its end.
// Mirrors AlternativePaymentRequestTTL in the backend.
const REQUEST_TTL_MS = 5 * 60 * 1000;

const UNKNOWN_REQUEST = 0;

/**
 * Tracks bills that have a guest-initiated payment awaiting operator
 * confirmation, surfaced as a subtle row badge in the bills surface. State is
 * intentionally ephemeral (client-only, not persisted): a page reload clears it,
 * which is correct — the operator re-reads live bill state on load. A pending
 * bill self-expires (with its request, or after PENDING_TTL_MS when the event
 * names none) so an abandoned flow doesn't strand the badge. A bill can have several requests waiting, so confirming, cancelling or
 * rejecting one (request_id) ends only that one, and an online payment ends
 * none. bill.closed, or a bill.updated that moves the bill to a settled
 * (non-active) status, clears the bill at once.
 */
export function usePendingPaymentBills(
  businessId: number,
  enabled = true,
): Set<number> {
  const [pending, setPending] = useState<Set<number>>(() => new Set());
  // Bill id -> waiting request id -> its expiry timer.
  const requestsRef = useRef<
    Map<number, Map<number, ReturnType<typeof setTimeout>>>
  >(new Map());

  const clearBill = useCallback((billId: number) => {
    requestsRef.current.get(billId)?.forEach((timer) => clearTimeout(timer));
    requestsRef.current.delete(billId);
    setPending((prev) => {
      if (!prev.has(billId)) return prev;
      const next = new Set(prev);
      next.delete(billId);
      return next;
    });
  }, []);

  const clearRequest = useCallback(
    (billId: number, requestId: number) => {
      const requests = requestsRef.current.get(billId);
      if (!requests) return;
      // A backend up to 1.1.0 announces requests without their id.
      const known = requests.has(requestId) ? requestId : UNKNOWN_REQUEST;
      clearTimeout(requests.get(known));
      requests.delete(known);
      if (requests.size === 0) clearBill(billId);
    },
    [clearBill],
  );

  const handleEvent = useCallback(
    (event: SSEEvent) => {
      const data = event.data as {
        bill_id?: number;
        id?: number;
        status?: string;
        request_id?: number;
      };
      const billId = typeof data.bill_id === "number" ? data.bill_id : data.id;
      if (typeof billId !== "number") return;
      const requestId = data.request_id ?? UNKNOWN_REQUEST;

      switch (event.type) {
        case "payment.pending": {
          setPending((prev) => {
            if (prev.has(billId)) return prev;
            const next = new Set(prev);
            next.add(billId);
            return next;
          });
          const requests = requestsRef.current.get(billId) ?? new Map();
          requestsRef.current.set(billId, requests);
          clearTimeout(requests.get(requestId));
          requests.set(
            requestId,
            setTimeout(
              () => clearRequest(billId, requestId),
              requestId === UNKNOWN_REQUEST ? PENDING_TTL_MS : REQUEST_TTL_MS,
            ),
          );
          break;
        }
        case "payment.received":
        case "payment.request.resolved":
          clearRequest(billId, requestId);
          break;
        case "bill.closed":
        case "bill.abandoned":
          clearBill(billId);
          break;
        case "bill.updated":
          // Only a transition to a settled (non-active) status means the pending
          // payment resolved. An unrelated bill.updated (e.g. a menu edit) keeps
          // the badge until confirmation or the TTL.
          if (data.status && !isActiveBillStatus(data.status)) {
            clearBill(billId);
          }
          break;
      }
    },
    [clearBill, clearRequest],
  );

  useSSEEvents({ businessId, enabled, onEvent: handleEvent });

  useEffect(() => {
    const bills = requestsRef.current;
    return () => {
      bills.forEach((requests) =>
        requests.forEach((timer) => clearTimeout(timer)),
      );
      bills.clear();
    };
  }, []);

  return pending;
}
