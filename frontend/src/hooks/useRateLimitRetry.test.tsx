/** @jest-environment jsdom */
import { act, renderHook } from "@testing-library/react";
import { useRateLimitRetry } from "./useRateLimitRetry";

const refused = (seconds: number) => ({
  response: { status: 429, headers: { "retry-after": String(seconds) } },
});

beforeEach(() => jest.useFakeTimers());
afterEach(() => jest.useRealTimers());

it("loads again once the server's wait is over, and only once", () => {
  const retry = jest.fn();
  const { result } = renderHook(() => useRateLimitRetry(retry));
  act(() => {
    expect(result.current.noteFailure(refused(3))).toBe(true);
  });
  expect(result.current.secondsLeft).toBe(3);
  act(() => void jest.advanceTimersByTime(2_000));
  expect(retry).not.toHaveBeenCalled();
  act(() => void jest.advanceTimersByTime(20_000));
  expect(retry).toHaveBeenCalledTimes(1);
});

it("leaves other failures to the page", () => {
  const { result } = renderHook(() => useRateLimitRetry(jest.fn()));
  act(() => {
    expect(result.current.noteFailure(new Error("offline"))).toBe(false);
  });
  expect(result.current.secondsLeft).toBeNull();
});

it("does not load again for a page the guest left", () => {
  const retry = jest.fn();
  const { result, unmount } = renderHook(() => useRateLimitRetry(retry));
  unmount();
  result.current.noteFailure(refused(1));
  jest.advanceTimersByTime(20_000);
  expect(retry).not.toHaveBeenCalled();
});

it("waits as long as the bill read says, which throws its own error", () => {
  const retry = jest.fn();
  const { result } = renderHook(() => useRateLimitRetry(retry));
  act(() => {
    expect(
      result.current.noteFailure(
        Object.assign(new Error("busy"), {
          name: "RateLimitCooldownError",
          retryAfterSeconds: 9,
        }),
      ),
    ).toBe(true);
  });
  expect(result.current.secondsLeft).toBe(9);
});
