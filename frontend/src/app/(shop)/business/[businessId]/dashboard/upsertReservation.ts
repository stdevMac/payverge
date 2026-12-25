import type { Reservation } from "@/api/reservations";

/**
 * Put a new reservation in the list. The list may hold it already, from a load
 * at the same moment or an event sent again after a reconnect.
 */
export function upsertReservation(
  list: Reservation[],
  reservation: Reservation,
): Reservation[] {
  return list.some((r) => r.id === reservation.id)
    ? list.map((r) => (r.id === reservation.id ? reservation : r))
    : [...list, reservation];
}
