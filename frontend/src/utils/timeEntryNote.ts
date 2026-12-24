/**
 * The manager's reason for rejecting a time entry. The server has no column for
 * it and appends "Rejected: <reason>" to the note, so the last one is current.
 */
export function rejectionReason(note: string | null | undefined): string {
  const marker = "Rejected: ";
  const at = (note ?? "").lastIndexOf(marker);
  return at < 0 ? "" : (note ?? "").slice(at + marker.length).trim();
}
