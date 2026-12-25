/** @jest-environment jsdom */
import React from "react";
import { render } from "@testing-library/react";
import { usePublishedHeight } from "./usePublishedHeight";

const VAR = "--bar-height";
const published = () => document.documentElement.style.getPropertyValue(VAR);

it("follows the height of the bar and cleans up after it", () => {
  let grow = () => {};
  const original = globalThis.ResizeObserver;
  globalThis.ResizeObserver = class {
    constructor(callback: () => void) {
      grow = callback;
    }
    observe() {}
    unobserve() {}
    disconnect() {}
  } as unknown as typeof ResizeObserver;
  let height = 76;
  const spy = jest
    .spyOn(HTMLElement.prototype, "offsetHeight", "get")
    .mockImplementation(() => height);
  try {
    const Bar = () => <div ref={usePublishedHeight(VAR, (h) => Math.max(88, h + 12))} />;
    const { unmount } = render(<Bar />);
    expect(published()).toBe("88px");
    // Text at 150%.
    height = 107;
    grow();
    expect(published()).toBe("119px");
    unmount();
    expect(published()).toBe("");
  } finally {
    spy.mockRestore();
    globalThis.ResizeObserver = original;
  }
});
