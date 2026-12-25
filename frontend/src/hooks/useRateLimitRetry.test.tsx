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

describe("a page that still shows what it remembered", () => {
  const start = () => {
    const retry = jest.fn();
    const { result } = renderHook(() => useRateLimitRetry(retry));
    const fail = (error: unknown, keepRetrying = true) =>
      act(() => void result.current.noteFailure(error, { keepRetrying }));
    return { retry, result, fail };
  };
  const wait = (seconds: number) =>
    act(() => void jest.advanceTimersByTime(seconds * 1000));

  it("goes on after a network error, each time later, at most a minute apart", () => {
    const { retry, result, fail } = start();
    fail(refused(1));
    wait(1);
    for (const seconds of [5, 5, 8, 16, 32, 60, 60]) {
      retry.mockClear();
      fail(new Error("Network Error"));
      expect(result.current.secondsLeft).toBeNull();
      wait(seconds - 1);
      expect(retry).not.toHaveBeenCalled();
      wait(1);
      expect(retry).toHaveBeenCalledTimes(1);
    }
  });

  it("does not start by itself, and ends when it is told to", () => {
    const { retry, fail } = start();
    fail(new Error("Network Error"));
    wait(120);
    fail(refused(1));
    wait(1);
    expect(retry).toHaveBeenCalledTimes(1);
    fail({ response: { status: 404 } }, false);
    wait(120);
    expect(retry).toHaveBeenCalledTimes(1);
  });

  it("tries at once when the phone is online again, but not before a refusal ends", () => {
    const { retry, fail } = start();
    fail(refused(30));
    act(() => void window.dispatchEvent(new Event("online")));
    expect(retry).not.toHaveBeenCalled();
    wait(30);
    fail(new Error("Network Error"));
    act(() => void window.dispatchEvent(new Event("online")));
    expect(retry).toHaveBeenCalledTimes(2);
    wait(120);
    expect(retry).toHaveBeenCalledTimes(2);
  });
});
