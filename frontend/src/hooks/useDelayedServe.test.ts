/** @jest-environment jsdom */
import { act, renderHook } from "@testing-library/react";
import { SERVE_HOLD_MS, useDelayedServe } from "./useDelayedServe";

beforeEach(() => jest.useFakeTimers());
afterEach(() => jest.useRealTimers());

const setup = () => {
  const send = jest.fn();
  return { send, ...renderHook(() => useDelayedServe(send)) };
};

it("sends once, after the wait", () => {
  const { send, result } = setup();
  act(() => {
    result.current.serve(7);
    result.current.serve(7);
  });
  expect(result.current.servingIds.has(7)).toBe(true);
  expect(send).not.toHaveBeenCalled();
  act(() => void jest.advanceTimersByTime(SERVE_HOLD_MS));
  expect(send).toHaveBeenCalledTimes(1);
  expect(send).toHaveBeenCalledWith(7);
  expect(result.current.servingIds.has(7)).toBe(false);
});

it("sends nothing after an undo", () => {
  const { send, result } = setup();
  act(() => result.current.serve(7));
  act(() => void jest.advanceTimersByTime(1000));
  act(() => result.current.undo(7));
  act(() => void jest.advanceTimersByTime(SERVE_HOLD_MS));
  expect(send).not.toHaveBeenCalled();
  expect(result.current.servingIds.size).toBe(0);
});

it("does not take the second tap of a double tap for an undo", () => {
  const { send, result } = setup();
  act(() => result.current.serve(7));
  act(() => void jest.advanceTimersByTime(100));
  act(() => result.current.undo(7));
  act(() => void jest.advanceTimersByTime(SERVE_HOLD_MS));
  expect(send).toHaveBeenCalledTimes(1);
});

it("sends at once when the person leaves the board", () => {
  const { send, result, unmount } = setup();
  act(() => result.current.serve(7));
  unmount();
  expect(send).toHaveBeenCalledWith(7);
});

it("sends the waiting orders when the page is reloaded or closed", () => {
  const send = jest.fn();
  const sendOnExit = jest.fn();
  const { result, unmount } = renderHook(() =>
    useDelayedServe(send, SERVE_HOLD_MS, sendOnExit),
  );
  act(() => result.current.serve(7));
  act(() => void window.dispatchEvent(new Event("pagehide")));
  expect(sendOnExit).toHaveBeenCalledWith(7);
  // Only once, also when the page comes back from the browser's cache.
  act(() => void jest.advanceTimersByTime(SERVE_HOLD_MS));
  unmount();
  expect(sendOnExit).toHaveBeenCalledTimes(1);
  expect(send).not.toHaveBeenCalled();
});
