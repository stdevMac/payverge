/** @jest-environment jsdom */
import React from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import CartBar from "./CartBar";

/** "Add" and, once something is in the cart, the bar under the same finger. */
function Menu({ onOpen }: { onOpen: () => void }) {
  const [count, setCount] = React.useState(0);
  return count === 0 ? (
    <button onClick={() => setCount(1)}>Add</button>
  ) : (
    <CartBar onOpen={onOpen}>View cart</CartBar>
  );
}

describe("CartBar", () => {
  beforeEach(() => jest.useFakeTimers());
  afterEach(() => jest.useRealTimers());

  it("does not open the cart with the second tap of a double tap on Add", () => {
    const onOpen = jest.fn();
    render(<Menu onOpen={onOpen} />);
    fireEvent.click(screen.getByText("Add"));
    act(() => void jest.advanceTimersByTime(150));
    fireEvent.click(screen.getByRole("button", { name: "View cart" }));
    expect(onOpen).not.toHaveBeenCalled();

    act(() => void jest.advanceTimersByTime(400));
    fireEvent.click(screen.getByRole("button", { name: "View cart" }));
    expect(onOpen).toHaveBeenCalledTimes(1);
  });

  it("does not open from a touch that began elsewhere", () => {
    const onOpen = jest.fn();
    render(<CartBar onOpen={onOpen}>View cart</CartBar>);
    act(() => void jest.advanceTimersByTime(1000));
    const bar = screen.getByRole("button", { name: "View cart" });
    fireEvent.touchEnd(bar);
    fireEvent.pointerUp(bar, { pointerType: "touch" });
    expect(onOpen).not.toHaveBeenCalled();
  });

  it("opens with the keyboard", () => {
    const onOpen = jest.fn();
    render(<CartBar onOpen={onOpen}>View cart</CartBar>);
    act(() => void jest.advanceTimersByTime(1000));
    const bar = screen.getByRole("button", { name: "View cart" });
    fireEvent.keyDown(bar, { key: "Enter" });
    fireEvent.keyUp(bar, { key: "Enter" });
    expect(onOpen).toHaveBeenCalledTimes(1);
  });
});
