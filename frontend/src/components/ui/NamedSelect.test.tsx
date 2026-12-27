/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { SelectItem } from "@nextui-org/react";
import { computeAccessibleName } from "dom-accessibility-api";
import { NamedSelect } from "./NamedSelect";
import { labelledByTargetsHaveText } from "./namedControl";

describe("NamedSelect (#446)", () => {
  it("names the trigger by purpose and current value, not value alone", () => {
    render(
      <NamedSelect
        name="Font Family"
        valueLabel="Sans (DM Sans)"
        selectedKeys={["Inter"]}
      >
        <SelectItem key="Inter" value="Inter">
          Sans (DM Sans)
        </SelectItem>
        <SelectItem key="Serif" value="Serif">
          Serif (DM Serif Display)
        </SelectItem>
      </NamedSelect>,
    );
    const trigger = screen.getByRole("button", {
      name: "Font Family, Sans (DM Sans)",
    });
    expect(computeAccessibleName(trigger)).toBe("Font Family, Sans (DM Sans)");
    expect(computeAccessibleName(trigger)).not.toBe("Sans (DM Sans)");
    expect(labelledByTargetsHaveText(trigger)).toBe(true);
  });

  it("updates the accessible name when the selected value changes", () => {
    const { rerender } = render(
      <NamedSelect
        name="Menu layout"
        valueLabel="Grid"
        selectedKeys={["grid"]}
      >
        <SelectItem key="grid" value="grid">
          Grid
        </SelectItem>
        <SelectItem key="list" value="list">
          List
        </SelectItem>
      </NamedSelect>,
    );
    expect(
      screen.getByRole("button", { name: "Menu layout, Grid" }),
    ).toBeInTheDocument();

    rerender(
      <NamedSelect
        name="Menu layout"
        valueLabel="List"
        selectedKeys={["list"]}
      >
        <SelectItem key="grid" value="grid">
          Grid
        </SelectItem>
        <SelectItem key="list" value="list">
          List
        </SelectItem>
      </NamedSelect>,
    );
    expect(
      screen.getByRole("button", { name: "Menu layout, List" }),
    ).toBeInTheDocument();
  });

  it("closes and keeps the choice when it is picked again", async () => {
    const onChange = jest.fn();
    render(
      <NamedSelect
        name="Menu layout"
        valueLabel="Grid"
        selectedKeys={["grid"]}
        onChange={onChange}
      >
        <SelectItem key="grid">Grid</SelectItem>
        <SelectItem key="list">List</SelectItem>
      </NamedSelect>,
    );
    const trigger = screen.getByRole("button", { name: "Menu layout, Grid" });
    fireEvent.click(trigger);
    fireEvent.click(await screen.findByRole("option", { name: "Grid" }));
    await waitFor(() =>
      expect(trigger).toHaveAttribute("aria-expanded", "false"),
    );
    expect(onChange).not.toHaveBeenCalled();
    expect(trigger).toHaveTextContent("Grid");
  });
});
