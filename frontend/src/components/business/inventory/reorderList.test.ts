import { buildReorderRows, buildReorderCsv } from "./reorderList";
import type { InventoryItemHealth } from "@/api/inventory";

const low: InventoryItemHealth[] = [
  {
    id: 1,
    name: "Flour",
    unit: "kg",
    current_quantity: 2,
    reorder_threshold: 10,
    status: "low_stock",
  },
  {
    id: 2,
    name: "=EVIL()",
    unit: "u",
    current_quantity: 0,
    reorder_threshold: 5,
    status: "out_of_stock",
  },
];

it("computes suggested minimum order back to threshold", () => {
  const rows = buildReorderRows(low, []);
  expect(rows[0].suggested).toBe(8); // 10 - 2
  expect(rows[1].suggested).toBe(5); // 5 - 0
});

it("shows quantities without floating-point noise", () => {
  const item = (id: number, current: number, threshold: number) => ({
    ...low[0],
    id,
    current_quantity: current,
    reorder_threshold: threshold,
  });
  const rows = buildReorderRows(
    [item(1, 0.9, 1.2), item(2, 0.1 + 0.2, 0.1 + 0.2), item(3, 0.9998, 1)],
    [],
  );
  const byId = Object.fromEntries(rows.map((row) => [row.id, row]));
  expect(byId[1]).toMatchObject({ onHand: 0.9, threshold: 1.2, suggested: 0.3 });
  expect(byId[2]).toMatchObject({ onHand: 0.3, threshold: 0.3, suggested: 0 });
  // A tiny shortage is still something to order.
  expect(byId[3].suggested).toBe(0.001);
  expect(buildReorderCsv(rows, [])).toContain("Flour,kg,0.9,1.2,0.3");
});

it("escapes formula-prefixed names in the CSV", () => {
  const csv = buildReorderCsv(buildReorderRows(low, []), [
    "Name",
    "Unit",
    "On hand",
    "Reorder at",
    "Order at least",
  ]);
  expect(csv).toContain("'=EVIL()");
  expect(csv.split("\n")).toHaveLength(3); // header + 2 rows
});
