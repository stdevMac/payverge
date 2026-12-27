/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { visibleTextNotInName } from "@/__tests__/_axeNames";
import InventoryToolbar from "./InventoryToolbar";

describe("InventoryToolbar", () => {
  it("names the sort picker by the text it shows", async () => {
    const onChange = jest.fn();
    const { container } = render(
      <InventoryToolbar
        state={{ search: "", category: "", status: "all", sort: "name" }}
        onChange={onChange}
        categories={["Drinks"]}
        counts={{ all: 1, healthy: 1, low: 0, out: 0 }}
        shown={1}
        total={1}
        onExport={jest.fn()}
        t={(key) => key}
        tWith={(key) => key}
      />,
    );

    const sort = screen.getByRole("button", {
      name: "toolbar.sortLabel toolbar.sort.name",
    });
    expect(await visibleTextNotInName(container)).toEqual([]);

    fireEvent.click(sort);
    fireEvent.click(
      await screen.findByRole("option", { name: "toolbar.sort.value" }),
    );
    expect(onChange).toHaveBeenCalledWith({ sort: "value" });
  });

  it("keeps the order when the one in use is chosen again, or on Escape", async () => {
    const onChange = jest.fn();
    render(
      <InventoryToolbar
        state={{ search: "", category: "", status: "all", sort: "value" }}
        onChange={onChange}
        categories={["Drinks"]}
        counts={{ all: 1, healthy: 1, low: 0, out: 0 }}
        shown={1}
        total={1}
        onExport={jest.fn()}
        t={(key) => key}
        tWith={(key) => key}
      />,
    );
    const sort = screen.getByRole("button", { name: /toolbar.sortLabel/ });
    fireEvent.click(sort);
    fireEvent.click(
      await screen.findByRole("option", { name: "toolbar.sort.value" }),
    );
    fireEvent.click(sort);
    fireEvent.keyDown(
      await screen.findByRole("option", { name: "toolbar.sort.value" }),
      { key: "Escape" },
    );
    expect(onChange).not.toHaveBeenCalled();
  });
});
