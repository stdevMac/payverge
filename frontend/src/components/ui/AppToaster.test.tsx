/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import toast from "react-hot-toast";
import { AppToaster, useToastsBelow } from "./AppToaster";

const pointer = (
  type: string,
  pointerType: string,
  target: EventTarget = container(),
) =>
  act(() => {
    const event = new Event(type, { bubbles: true });
    Object.defineProperty(event, "pointerType", { value: pointerType });
    target.dispatchEvent(event);
  });
const container = () =>
  document.querySelector("[data-rht-toaster]") as HTMLElement;
const wait = (ms: number) => {
  for (let passed = 0; passed < ms; passed += 500) {
    act(() => void jest.advanceTimersByTime(500));
  }
};

beforeEach(() => jest.useFakeTimers());
afterEach(() => {
  act(() => toast.remove());
  jest.useRealTimers();
});

function show() {
  render(<AppToaster position="top-right" />);
  act(() => {
    toast.success("Saved", { duration: 2000 });
    toast.error("Not saved", { duration: 4000 });
  });
}

it("still closes notices by themselves after a tap", () => {
  show();
  pointer("pointerdown", "touch");
  // The browser sends these after a tap, and no leave when the toast is gone.
  fireEvent.mouseEnter(container());
  wait(10_000);
  expect(screen.queryByText("Saved")).toBeNull();
  expect(screen.queryByText("Not saved")).toBeNull();
});

it("keeps notices while a mouse is over them", () => {
  show();
  pointer("pointermove", "mouse");
  fireEvent.mouseEnter(container());
  wait(10_000);
  expect(screen.getByText("Saved")).toBeInTheDocument();
  fireEvent.mouseLeave(container());
  wait(10_000);
  expect(screen.queryByText("Saved")).toBeNull();
});

it("goes on when a clicked notice vanished under the mouse", () => {
  show();
  fireEvent.mouseEnter(container());
  pointer("pointermove", "mouse");
  wait(5_000);
  expect(screen.getByText("Saved")).toBeInTheDocument();
  // No mouseleave: the element under the pointer is gone.
  pointer("pointermove", "mouse", document.body);
  wait(10_000);
  expect(screen.queryByText("Saved")).toBeNull();
});

it("closes a plain notice on tap, but not one with its own buttons", () => {
  show();
  act(() => void toast(<button type="button">Undo</button>, { duration: Infinity }));
  fireEvent.click(screen.getByText("Not saved"));
  fireEvent.click(screen.getByText("Undo"));
  wait(1_500);
  expect(screen.queryByText("Not saved")).toBeNull();
  expect(screen.getByText("Undo")).toBeInTheDocument();
});

it("stays usable while a dialog hides the rest of the page", () => {
  show();
  expect(container().closest("[data-react-aria-top-layer]")).not.toBeNull();
});

it("moves to the bottom while a screen needs its top", () => {
  const Kitchen = () => {
    useToastsBelow();
    return null;
  };
  show();
  const row = () => screen.getByText("Saved").closest("[style*='position: absolute']") as HTMLElement;
  expect(row().style.top).toBe("0px");
  const { unmount } = render(<Kitchen />);
  expect(row().style.bottom).toBe("0px");
  unmount();
  expect(row().style.top).toBe("0px");
});
