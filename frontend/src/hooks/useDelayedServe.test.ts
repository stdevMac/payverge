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
