export type SlotState = "open" | "waitlist" | "unavailable";

// Reason codes whose slots can never be booked OR waitlisted: the backend's
// window validation rejects these times before its waitlist fallback runs, so
// offering them as selectable guarantees a failed submission.
const HARD_UNAVAILABLE_REASONS = new Set([
  "outside_advance_window",
  "outside_operating_window",
  "reservation_max_advance",
]);

export function getGuestSlotState(
  slot: { available_tables: number; reason_code?: string },
  waitlistAvailable: boolean,
): SlotState {
  if (slot.available_tables > 0) {
    return "open";
  }
  if (
    waitlistAvailable &&
    !HARD_UNAVAILABLE_REASONS.has(slot.reason_code ?? "")
  ) {
    return "waitlist";
  }
  return "unavailable";
}
