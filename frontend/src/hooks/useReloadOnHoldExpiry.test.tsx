/** @jest-environment jsdom */
import { renderHook } from "@testing-library/react";
import { useReloadOnHoldExpiry } from "./useReloadOnHoldExpiry";

beforeEach(() => jest.useFakeTimers());
afterEach(() => jest.useRealTimers());

const held = (id: number, inMs: number) => ({
  id,
  status: "held",
  hold_expires_at: new Date(Date.now() + inMs).toISOString(),
});

it("asks when a share runs out, and again while it is still listed", () => {
  const reload = jest.fn();
  const first = held(1, 60_000);
  const second = held(2, 600_000);
  const { rerender, unmount } = renderHook(
    ({ shares }) => useReloadOnHoldExpiry(shares, reload),
    { initialProps: { shares: [first, second] } },
  );
  jest.advanceTimersByTime(60_000);
  expect(reload).not.toHaveBeenCalled();
  jest.advanceTimersByTime(1_500);
  expect(reload).toHaveBeenCalledTimes(1);
  // This device's clock is ahead: the server still lists the share.
  rerender({ shares: [{ ...first }, second] });
  jest.advanceTimersByTime(30_000);
  expect(reload).toHaveBeenCalledTimes(2);
  // Gone: quiet until the next one runs out.
  rerender({ shares: [second] });
  jest.advanceTimersByTime(300_000);
  expect(reload).toHaveBeenCalledTimes(2);
  jest.advanceTimersByTime(300_000);
  expect(reload.mock.calls.length).toBeGreaterThan(2);
  unmount();
  const calls = reload.mock.calls.length;
  jest.advanceTimersByTime(300_000);
  expect(reload).toHaveBeenCalledTimes(calls);
});
