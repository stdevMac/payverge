/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { Select, SelectItem } from "@nextui-org/react";
import { visibleTextNotInName } from "@/__tests__/_axeNames";
import { LabelledSelect } from "./LabelledSelect";

const tables = [
  <SelectItem key="1">Table 1</SelectItem>,
  <SelectItem key="2">Table 2</SelectItem>,
];

describe("LabelledSelect", () => {
  it("is needed: axe rejects the name NextUI gives", async () => {
    const { container } = render(
      <Select label="Select Table" placeholder="Choose a table">
        {tables}
      </Select>,
    );
    expect(await visibleTextNotInName(container)).toHaveLength(1);
  });

  it.each([
    ["the placeholder", [], "Select Table Choose a table"],
    ["the chosen value", ["1"], "Select Table Table 1"],
  ])("names the trigger by its label and %s", async (_case, keys, name) => {
    const { container } = render(
      <LabelledSelect
        label="Select Table"
        placeholder="Choose a table"
        selectedKeys={keys}
      >
        {tables}
      </LabelledSelect>,
    );
    expect(screen.getByRole("button", { name })).toBeInTheDocument();
    expect(await visibleTextNotInName(container)).toEqual([]);
  });

  it.each([
    ["a placeholder", { placeholder: "Choose a table" }],
    ["a description", { description: "Only free tables" }],
  ])("covers an outside label with %s", async (_case, props) => {
    const { container } = render(
      <LabelledSelect
        label="Select Table"
        labelPlacement="outside"
        selectedKeys={["1"]}
        {...props}
      >
        {tables}
      </LabelledSelect>,
    );
    expect(
      screen.getByRole("button", { name: "Select Table Table 1" }),
    ).toBeInTheDocument();
    expect(await visibleTextNotInName(container)).toEqual([]);
  });

  it("takes a label with markup", async () => {
    const { container } = render(
      <LabelledSelect
        label={
          <>
            Country <span aria-hidden="true">*</span>
          </>
        }
        selectedKeys={["1"]}
      >
        {tables}
      </LabelledSelect>,
    );
    expect(
      screen.getByRole("button", { name: "Country Table 1" }),
    ).toBeInTheDocument();
    expect(await visibleTextNotInName(container)).toEqual([]);
  });

  it.each(["onChange", "onSelectionChange"])(
    "keeps the choice when it is picked again or on Escape (%s)",
    async (handler) => {
      const onPick = jest.fn();
      render(
        <LabelledSelect
          label="Select Table"
          selectedKeys={["1"]}
          {...{ [handler]: onPick }}
        >
          {tables}
        </LabelledSelect>,
      );
      const trigger = screen.getByRole("button", { name: /Select Table/ });
      const closed = () =>
        waitFor(() =>
          expect(trigger).toHaveAttribute("aria-expanded", "false"),
        );
      fireEvent.click(trigger);
      fireEvent.click(await screen.findByRole("option", { name: "Table 1" }));
      await closed();
      fireEvent.click(trigger);
      fireEvent.keyDown(
        await screen.findByRole("option", { name: "Table 1" }),
        { key: "Escape" },
      );
      await closed();
      expect(onPick).not.toHaveBeenCalled();
      fireEvent.click(trigger);
      fireEvent.click(await screen.findByRole("option", { name: "Table 2" }));
      expect(onPick).toHaveBeenCalledTimes(1);
    },
  );

  it("still opens and reports the choice", async () => {
    const onSelectionChange = jest.fn();
    render(
      <LabelledSelect
        label="Select Table"
        placeholder="Choose a table"
        onSelectionChange={onSelectionChange}
      >
        {tables}
      </LabelledSelect>,
    );
    fireEvent.click(screen.getByRole("button", { name: /^Select Table/ }));
    fireEvent.click(await screen.findByRole("option", { name: "Table 2" }));
    expect(Array.from(onSelectionChange.mock.calls[0][0])).toEqual(["2"]);
  });
});
