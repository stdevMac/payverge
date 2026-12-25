/**
 * The manager's reason for rejecting a time entry. The server has no column for
 * it and appends "Rejected: <reason>" to the note, so the last one is current.
 */
export function rejectionReason(note: string | null | undefined): string {
  const marker = "Rejected: ";
  const at = (note ?? "").lastIndexOf(marker);
  return at < 0 ? "" : (note ?? "").slice(at + marker.length).trim();
}

/**
 * What the server notes on a punch it closed because the person lost access
 * (AccessRemovedClockNote). Stored in English and shown translated.
 */
export const ACCESS_REMOVED_NOTE = "Closed when access was removed";
