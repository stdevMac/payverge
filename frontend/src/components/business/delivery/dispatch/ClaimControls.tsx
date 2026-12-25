import React, { useState } from "react";

/** The claim fields a delivery carries on every dispatch read. */
export interface ClaimableOrder {
  id: number;
  /** Dispatcher claim holder (one operator at a time). */
  claimed_by_staff_id?: number | null;
  claimed_by_name?: string;
  claimed_by_role?: string;
  claimed_at?: string | null;
}

interface ClaimControlsProps {
  order: ClaimableOrder;
  onClaim?: (opts?: { steal?: boolean }) => void | Promise<void>;
  onRelease?: () => void | Promise<void>;
  /** Current operator staff id (null for owner principal). */
  myStaffId?: number | null;
  /** When true, show take-over for claims held by someone else. */
  canSteal?: boolean;
  /** Translates a key of the dispatch namespace, with an English fallback. */
  t: (key: string, fallback: string) => string;
}

/** True when the claim on this order is younger than five minutes. */
function claimIsFresh(order: ClaimableOrder): boolean {
  return (
    !!order.claimed_at &&
    Date.now() - new Date(order.claimed_at).getTime() < 5 * 60 * 1000
  );
}

/** True when this person holds the order (myStaffId is null for the owner). */
export function holdsClaim(
  order: ClaimableOrder,
  myStaffId: number | null,
): boolean {
  return (
    claimIsFresh(order) &&
    ((myStaffId != null && order.claimed_by_staff_id === myStaffId) ||
      (myStaffId == null &&
        order.claimed_by_staff_id == null &&
        order.claimed_by_role === "owner"))
  );
}

/**
 * Multi-operator dispatch claim lock (L4-8). The backend refuses to advance,
 * assign, edit or cancel an order its caller has not claimed, whatever the
 * status, so this belongs next to those actions on every dispatch surface.
 */
export function ClaimControls({
  order,
  onClaim,
  onRelease,
  myStaffId = null,
  canSteal = false,
  t,
}: ClaimControlsProps) {
  const [claimBusy, setClaimBusy] = useState(false);
  const claimFresh = claimIsFresh(order);
  const heldByMe = holdsClaim(order, myStaffId);
  const heldByOther =
    claimFresh && !heldByMe && Boolean(order.claimed_by_name || order.claimed_at);

  return (
    <div
      data-testid="dispatch-claim-row"
      className="flex flex-wrap items-center gap-2 text-xs"
    >
      {heldByMe ? (
        <>
          <span className="rounded-full bg-brand/10 px-2 py-0.5 text-brand">
            {t("claim.heldByYou", "You hold this order")}
          </span>
          {onRelease && (
            <button
              type="button"
              data-testid="dispatch-release-btn"
              disabled={claimBusy}
              onClick={(e) => {
                e.stopPropagation();
                if (claimBusy) return;
                setClaimBusy(true);
                void Promise.resolve(onRelease())
                  .catch(() => {})
                  .finally(() => setClaimBusy(false));
              }}
              className="text-ink-600 underline-offset-2 hover:underline disabled:opacity-50"
            >
              {t("claim.release", "Release")}
            </button>
          )}
        </>
      ) : heldByOther ? (
        <>
          <span className="rounded-full bg-amber-50 px-2 py-0.5 text-amber-800">
            {t("claim.heldBy", "Held by {name}").replace(
              "{name}",
              order.claimed_by_name || t("claim.unclaimed", "Unclaimed"),
            )}
          </span>
          {canSteal && onClaim && (
            <button
              type="button"
              data-testid="dispatch-steal-btn"
              disabled={claimBusy}
              onClick={(e) => {
                e.stopPropagation();
                if (claimBusy) return;
                setClaimBusy(true);
                void Promise.resolve(onClaim({ steal: true }))
                  .catch(() => {})
                  .finally(() => setClaimBusy(false));
              }}
              className="text-amber-800 underline-offset-2 hover:underline disabled:opacity-50"
            >
              {t("claim.steal", "Take over")}
            </button>
          )}
        </>
      ) : (
        onClaim && (
          <button
            type="button"
            data-testid="dispatch-claim-btn"
            disabled={claimBusy}
            onClick={(e) => {
              e.stopPropagation();
              if (claimBusy) return;
              setClaimBusy(true);
              void Promise.resolve(onClaim())
                .catch(() => {})
                .finally(() => setClaimBusy(false));
            }}
            className="rounded-lg border border-warm-200 px-2 py-0.5 text-ink-700 hover:bg-warm-50 disabled:opacity-50"
          >
            {t("claim.claim", "Claim")}
          </button>
        )
      )}
    </div>
  );
}
