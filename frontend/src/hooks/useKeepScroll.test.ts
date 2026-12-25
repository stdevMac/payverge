/** @jest-environment jsdom */
import { act, renderHook } from "@testing-library/react";
import { useKeepScroll } from "./useKeepScroll";

const KEY = "menu-scroll";
let scrollTo: jest.Mock;

function pageHeight(pixels: number) {
  Object.defineProperty(document.documentElement, "scrollHeight", {
    configurable: true,
    value: pixels,
  });
}

beforeEach(() => {
  jest.useFakeTimers();
  sessionStorage.clear();
  scrollTo = jest.fn();
  window.scrollTo = scrollTo as unknown as typeof window.scrollTo;
  Object.defineProperty(window, "scrollY", { configurable: true, value: 0, writable: true });
  pageHeight(window.innerHeight);
});
afterEach(() => jest.useRealTimers());

function leaveAt(position: number) {
  const { unmount } = renderHook(() => useKeepScroll(KEY, true));
  (window as { scrollY: number }).scrollY = position;
  window.dispatchEvent(new Event("scroll"));
  unmount();
  (window as { scrollY: number }).scrollY = 0;
}

it("returns to the same place after Back, once the page is tall enough", () => {
  leaveAt(800);
  window.dispatchEvent(new PopStateEvent("popstate"));
  renderHook(() => useKeepScroll(KEY, true));
  act(() => void jest.advanceTimersByTime(100));
  expect(scrollTo).not.toHaveBeenCalled();
  pageHeight(window.innerHeight + 2000);
  act(() => void jest.advanceTimersByTime(100));
  expect(scrollTo).toHaveBeenCalledTimes(1);
  expect(scrollTo).toHaveBeenCalledWith({ top: 800, behavior: "instant" });
});

it("starts at the top when the guest came by a link", () => {
  leaveAt(800);
  pageHeight(window.innerHeight + 2000);
  renderHook(() => useKeepScroll(KEY, true));
  act(() => void jest.advanceTimersByTime(100));
  expect(scrollTo).not.toHaveBeenCalled();
});

it("does not pull the page away from a finger", () => {
  leaveAt(800);
  window.dispatchEvent(new PopStateEvent("popstate"));
  renderHook(() => useKeepScroll(KEY, true));
  window.dispatchEvent(new Event("touchstart"));
  pageHeight(window.innerHeight + 2000);
  act(() => void jest.advanceTimersByTime(100));
  expect(scrollTo).not.toHaveBeenCalled();
});
