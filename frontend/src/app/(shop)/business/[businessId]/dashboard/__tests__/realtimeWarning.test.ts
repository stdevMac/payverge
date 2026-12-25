/** @jest-environment node */
import { realtimeWarning } from "../realtimeWarning";

const live = {
  blocked: false,
  blockedReason: null,
  degraded: false,
  connected: true,
};

describe("realtimeWarning", () => {
  it.each([
    [{}, null],
    // Down, but still inside the grace period.
    [{ connected: false }, null],
    [{ connected: false, degraded: true }, "realtimeDisconnected"],
    [{ degraded: true }, null],
    [{ blocked: true, blockedReason: "business_closed" }, "realtimeBlocked"],
    [{ blocked: true, blockedReason: "business_suspended" }, "realtimeBlocked"],
    [{ blocked: true, blockedReason: "access_denied" }, "realtimeAccessDenied"],
    // The sign-in dialog says it.
    [{ blocked: true, blockedReason: "session_revoked" }, null],
    [{ blocked: true }, "realtimeBlockedGeneric"],
  ])("%j -> %s", (change, want) => {
    expect(realtimeWarning({ ...live, ...change })).toBe(want);
  });
});
