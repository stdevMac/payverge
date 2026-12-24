import type { SetupStatusResponse } from "@/api/onboarding";

/**
 * The setup guide's rules, kept free of React so every phase is testable.
 *
 *   setup    required steps are missing: menu, tables, business details
 *   service  ready to take orders, first payment not in yet
 *   paid     the first payment just came in (only where the guide was followed)
 *   complete reopened from Settings with every required step done
 *   hidden   nothing to say
 *
 * A field the backend left out is "unknown". It never counts as a "no".
 */
export type GuideView = "setup" | "service" | "paid" | "complete" | "hidden";

/** Same order as the backend's MissingRequiredSteps and the setup emails. */
export const REQUIRED_STEPS = ["menu", "tables", "business_profile"] as const;
export type RequiredStepId = (typeof REQUIRED_STEPS)[number];

const DAY_MS = 24 * 60 * 60 * 1000;

export function missingRequiredSteps(
  status: SetupStatusResponse,
): RequiredStepId[] {
  return REQUIRED_STEPS.filter((step) => !status.steps[step].done);
}

export interface GuideInputs {
  status: SetupStatusResponse;
  /** "Reopen setup" was pressed. */
  reopened: boolean;
  hiddenForToday: boolean;
  /** The "You're live" card was closed for good. */
  dismissed: boolean;
  /** This browser has shown the service phase for this venue. */
  serviceSeen: boolean;
  completedAt: string | null;
  now: number;
}

export function resolveGuideView({
  status,
  reopened,
  hiddenForToday,
  dismissed,
  serviceSeen,
  completedAt,
  now,
}: GuideInputs): GuideView {
  if (!status.required_done) {
    return hiddenForToday && !reopened ? "hidden" : "setup";
  }
  if (reopened) return "complete";
  if (dismissed) return "hidden";
  if (status.has_first_paid_bill === true) {
    // A venue that has traded for months must not be congratulated, and a
    // failed lookup reports "paid" while leaving has_first_order out.
    return serviceSeen && status.has_first_order !== undefined
      ? "paid"
      : "hidden";
  }
  if (status.has_first_paid_bill === false) return "service";
  // Unknown: only trust a venue that has just finished its setup.
  return completedAt !== null && now - new Date(completedAt).getTime() < DAY_MS
    ? "service"
    : "hidden";
}

export type ServiceStepId = "print" | "order" | "approve" | "pay";
export type StepState = "done" | "todo" | "unknown";

export interface ServiceProgress {
  order: StepState;
  approve: StepState;
  pay: StepState;
  /** What the card's main button does. */
  next: ServiceStepId;
}

export function resolveServiceProgress(
  status: SetupStatusResponse,
  {
    qrOpened,
    ordersAwaitingApproval,
  }: {
    /** The QR sheet was opened from this card. */
    qrOpened: boolean;
    /** Orders waiting in Kitchen; null while the live board is loading. */
    ordersAwaitingApproval: number | null;
  },
): ServiceProgress {
  const known = (flag: boolean | undefined): StepState =>
    flag === undefined ? "unknown" : flag ? "done" : "todo";
  const order = known(status.has_first_order);
  const pay = known(status.has_first_paid_bill);
  const approve: StepState =
    pay === "done"
      ? "done"
      : order !== "done"
        ? order
        : ordersAwaitingApproval === null
          ? "unknown"
          : ordersAwaitingApproval === 0
            ? "done"
            : "todo";

  let next: ServiceStepId;
  if (order === "done") next = approve === "done" ? "pay" : "approve";
  else next = status.qr_previewed || qrOpened ? "order" : "print";
  return { order, approve, pay, next };
}
