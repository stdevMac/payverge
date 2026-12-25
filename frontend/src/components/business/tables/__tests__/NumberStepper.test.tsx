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
