/** @jest-environment jsdom */
import React from "react";
import fs from "fs";
import path from "path";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { Select, SelectItem } from "@nextui-org/react";
import {
  OPENING_PRESS_ATTRIBUTE,
  SelectOpeningPressGuard,
} from "./SelectOpeningPressGuard";

const blocked = () =>
  document.documentElement.hasAttribute(OPENING_PRESS_ATTRIBUTE);

describe("SelectOpeningPressGuard", () => {
  beforeEach(() => {
    jest.useFakeTimers();
    render(
      <>
        <SelectOpeningPressGuard />
        <Select label="Which table?">
          {Array.from({ length: 15 }, (_, i) => (
            <SelectItem key={i}>{`Table ${i}`}</SelectItem>
          ))}
        </Select>
        <button type="button">Other</button>
      </>,
    );
  });
  afterEach(() => jest.useRealTimers());

  it("keeps the list closed to the pointer until the opening press is over", () => {
    const trigger = screen.getByRole("button", { name: /Which table/ });
    fireEvent.pointerDown(trigger);
    expect(blocked()).toBe(true);
    // The release, its mouseup and its click all fall in the same press.
    fireEvent.pointerUp(document.body);
    expect(blocked()).toBe(true);
    act(() => jest.advanceTimersByTime(1));
    expect(blocked()).toBe(false);
  });

  it("lets a held press be dragged to an option", () => {
    fireEvent.pointerDown(screen.getByRole("button", { name: /Which table/ }));
    act(() => jest.advanceTimersByTime(301));
    expect(blocked()).toBe(false);
  });

  it("ignores other buttons", () => {
    fireEvent.pointerDown(screen.getByRole("button", { name: "Other" }));
    expect(blocked()).toBe(false);
  });

  it("is wired into the app and its styles", () => {
    const read = (file: string) =>
      fs.readFileSync(path.join(process.cwd(), "src/app", file), "utf8");
    expect(read("providers.tsx")).toContain("<SelectOpeningPressGuard />");
    expect(read("globals.css")).toMatch(
      new RegExp(
        `html\\[${OPENING_PRESS_ATTRIBUTE}\\] \\[role="listbox"\\] \\{\\s*pointer-events: none;`,
      ),
    );
  });
});
