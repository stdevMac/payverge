import type { ChatMessage } from "@/api/chat";

/**
 * Refreshes a thread with its latest page (oldest first) without dropping the
 * older messages the reader already loaded. The page is authoritative for its own
 * range, so a message deleted there goes. When more than a page arrived meanwhile
 * the two no longer touch; starting over from the page avoids a silent gap.
 */
export function mergeLatestMessages(
  shown: ChatMessage[],
  latest: ChatMessage[],
  latestIsWholeHistory: boolean,
): ChatMessage[] {
  if (latestIsWholeHistory || latest.length === 0) return latest;
  const latestIds = new Set(latest.map((m) => m.id));
  if (!shown.some((m) => latestIds.has(m.id))) return latest;
  return [...shown.filter((m) => m.id < latest[0].id), ...latest];
}
