/** Keys of the `kitchenManager.warnings` texts. */
export type RealtimeWarning =
  | "realtimeBlocked"
  | "realtimeAccessDenied"
  | "realtimeBlockedGeneric"
  | "realtimeDisconnected";

/**
 * Why live updates are not arriving, or null. `degraded` already includes the
 * stream's grace period, so a short reconnect does not count.
 */
export function realtimeWarning(stream: {
  blocked: boolean;
  blockedReason: string | null;
  degraded: boolean;
  connected: boolean;
}): RealtimeWarning | null {
  if (stream.blocked) {
    switch (stream.blockedReason) {
      case "business_suspended":
      case "business_closed":
        return "realtimeBlocked";
      case "access_denied":
        return "realtimeAccessDenied";
      case "session_revoked":
        // The sign-in dialog says it (see useSSEEvents).
        return null;
      default:
        return "realtimeBlockedGeneric";
    }
  }
  return stream.degraded && !stream.connected ? "realtimeDisconnected" : null;
}
