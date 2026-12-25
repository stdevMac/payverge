/**
 * Bill-history actor as an operator should see it.
 *
 * The backend records the acting staff member's email (or a system tag) as
 * the history actor. The demo generator seeds staff as
 * `demo+admin<N>-business<N>-staff<N>@<domain>` and writes the system actors
 * `demo` / `demo-seed`; printing those verbatim leaks generator plumbing into
 * the bill timeline. They carry no information for the reader, so the
 * timeline omits the "by …" line for them. The same goes for
 * `crypto_refund_worker`, the background job that confirms on-chain refunds.
 * Real actors pass through unchanged.
 */
const SEEDED_DEMO_EMAIL = /^demo\+admin\d+-[^@\s]*@/i;
const HIDDEN_SYSTEM_ACTORS = new Set([
  "demo",
  "demo-seed",
  "crypto_refund_worker",
]);

export function displayBillHistoryActor(
  actor: string | null | undefined,
): string | null {
  const trimmed = actor?.trim();
  if (!trimmed) return null;
  if (HIDDEN_SYSTEM_ACTORS.has(trimmed.toLowerCase())) return null;
  if (SEEDED_DEMO_EMAIL.test(trimmed)) return null;
  // Payments are signed "staff:Ana"; without a name, "staff:12" says nothing.
  const staff = /^staff:\s*(.+)$/i.exec(trimmed)?.[1];
  if (staff) return /^\d+$/.test(staff) ? null : staff;
  // Order cancels are signed "user:7"; the number says nothing either.
  if (/^user:\s*\d+$/i.test(trimmed)) return null;
  return trimmed;
}
