/**
 * @jest-environment jsdom
 */
import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";

jest.mock("@nextui-org/react", () => ({
  Select: ({
    items,
    onSelectionChange,
    "aria-label": label,
  }: {
    items: { key: string; label: string }[];
    onSelectionChange: (keys: Set<string>) => void;
    "aria-label": string;
  }) => (
    <select aria-label={label} onChange={(e) => onSelectionChange(new Set([e.target.value]))}>
      {items.map((item) => (
        <option key={item.key} value={item.key}>
          {item.label}
        </option>
      ))}
    </select>
  ),
  SelectItem: () => null,
}));

const mockList = jest.fn();
jest.mock("@/api/spaces", () => ({
  ...jest.requireActual("@/api/spaces"),
  spacesApi: { list: (...args: unknown[]) => mockList(...args) },
}));

import TablesLiveMap from "../TablesLiveMap";

const square = (from: number, to: number) => [
  { x: from, y: 0 },
  { x: to, y: 0 },
  { x: to, y: 1000 },
  { x: from, y: 1000 },
];
const table = (table_id: number, x_mm: number) => ({
  table_id,
  shape: "square",
  x_mm,
  y_mm: 100,
  width_mm: 400,
  height_mm: 400,
});

it("filters by the region a table stands in", async () => {
  mockList.mockResolvedValue([
    {
      id: 1,
      name: "Main",
      status: "published",
      sort_order: 0,
      published_layout_json: {
        schema_version: 1,
        width_mm: 3000,
        height_mm: 1000,
        regions: [
          { name: "Bar", polygon_mm: square(0, 1000) },
          { name: "Terrace", polygon_mm: square(1000, 2000) },
        ],
        tables: [table(1, 100), table(2, 1100), table(3, 2100)],
      },
    },
  ]);
  render(
    <TablesLiveMap
      businessId={1}
      tables={[]}
      statusFilter="all"
      onStatusFilterChange={jest.fn()}
      onSelectTable={jest.fn()}
      t={(key) => key}
      statusLabel={(status) => status}
    />,
  );
  const filter = await screen.findByLabelText("liveMap.regionFilterAria");
  const shown = () =>
    screen.queryAllByTestId(/^live-map-table-/).map((node) => node.dataset.testid);
  expect(shown()).toHaveLength(3);
  fireEvent.change(filter, { target: { value: screen.getByText<HTMLOptionElement>("Terrace").value } });
  expect(shown()).toEqual(["live-map-table-2"]);
  fireEvent.change(filter, { target: { value: "none" } });
  expect(shown()).toEqual(["live-map-table-3"]);
});
