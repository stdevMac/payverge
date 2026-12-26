/** @jest-environment jsdom */
import React, { useState } from "react";
import { fireEvent, render, screen } from "@testing-library/react";

import NumberStepper from "../NumberStepper";

it("saves a typed number on Enter, once", () => {
  const onCommit = jest.fn();
  function Seats() {
    const [value, setValue] = useState(4);
    return (
      <NumberStepper
        id="seats"
        value={value}
        onChange={setValue}
        onCommit={onCommit}
        max={99}
        label="Seats"
        decreaseLabel="Fewer"
        increaseLabel="More"
      />
    );
  }
  render(<Seats />);
  const input = screen.getByLabelText("Seats");
  fireEvent.change(input, { target: { value: "6" } });
  expect(onCommit).not.toHaveBeenCalled();
  fireEvent.keyDown(input, { key: "Enter" });
  fireEvent.blur(input);
  expect(onCommit.mock.calls).toEqual([[6]]);
});

it.each(["1.440", "1,440", "1440"])("reads %s typed key by key as 1440", (typed) => {
  const onCommit = jest.fn();
  function Count() {
    const [value, setValue] = useState(4);
    return (
      <NumberStepper
        id="count"
        value={value}
        onChange={setValue}
        onCommit={onCommit}
        max={5000}
        label="Count"
        decreaseLabel="Fewer"
        increaseLabel="More"
      />
    );
  }
  render(<Count />);
  const input = screen.getByRole("spinbutton", { name: "Count" });
  for (let i = 1; i <= typed.length; i++) {
    fireEvent.change(input, { target: { value: typed.slice(0, i) } });
  }
  expect(input).toHaveValue(typed);
  fireEvent.keyDown(input, { key: "ArrowUp" });
  expect(input).toHaveValue("1441");
  expect(onCommit).not.toHaveBeenCalled();
  fireEvent.keyDown(input, { key: "ArrowDown" });
  fireEvent.blur(input);
  expect(onCommit.mock.calls).toEqual([[1440]]);
});
