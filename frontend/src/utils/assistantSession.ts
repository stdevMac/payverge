/** sessionStorage keys of the help assistant; both hold one person's words. */
export const OPS_SESSION_PREFIX = "payverge_ops_session_";
export const DIRECTOR_HANDOFF_PREFIX = "payverge_director_handoff_";

/** Forget the assistant conversations of whoever just signed out of this tab. */
export function clearAssistantSessions(): void {
  if (typeof window === "undefined") return;
  try {
    for (const key of Object.keys(window.sessionStorage)) {
      if (
        key.startsWith(OPS_SESSION_PREFIX) ||
        key.startsWith(DIRECTOR_HANDOFF_PREFIX)
      ) {
        window.sessionStorage.removeItem(key);
      }
    }
  } catch {
    // Storage unavailable: nothing was kept.
  }
}
