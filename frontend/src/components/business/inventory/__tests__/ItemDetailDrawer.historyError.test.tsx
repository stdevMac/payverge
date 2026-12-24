/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import ItemDetailDrawer from "../ItemDetailDrawer";

const mockListMovementsPage = jest.fn();
jest.mock("@/api/inventory", () => ({
  inventoryApi: {
    listMovementsPage: (...a: unknown[]) => mockListMovementsPage(...a),
  },
}));

const item = {
  id: 7,
  business_id: 42,
  name: "Tomatoes",
  unit: "kg",
  current_quantity: 22,
  reorder_threshold: 5,
  cost_per_unit: 1,
  is_active: true,
  created_at: "",
  updated_at: "",
};

const drawer = (extra: Partial<React.ComponentProps<typeof ItemDetailDrawer>> = {}) => (
  <ItemDetailDrawer
    isOpen
    item={item}
    businessId={42}
    usedBy={[]}
    formatValue={String}
    formatQty={(q, u) => `${q} ${u}`}
    statusLabel={(s) => s}
    statusTone={() => "default"}
    movementTypeLabel={(s) => s}
    onClose={jest.fn()}
    onAdjust={jest.fn()}
    onEdit={jest.fn()}
    onDelete={jest.fn()}
    t={(k) => k}
    {...extra}
  />
);

it("offers a retry when the history fails, never the empty state", async () => {
  mockListMovementsPage
    .mockRejectedValueOnce(new Error("down"))
    .mockResolvedValue({ movements: [], total: 0 });
  render(drawer());

  expect(await screen.findByTestId("item-movements-error")).toBeInTheDocument();
  expect(screen.queryByText("detail.noMovements")).not.toBeInTheDocument();

  fireEvent.click(screen.getByText("movements.retry"));
  expect(await screen.findByText("detail.noMovements")).toBeInTheDocument();
});

it("hides the actions and recipe links the role may not use", async () => {
  mockListMovementsPage.mockResolvedValue({ movements: [], total: 0 });
  render(drawer({ canAdjust: false, canEdit: false, usedBy: null }));
  await screen.findByText("detail.noMovements");
  for (const key of ["detail.adjust", "detail.edit", "detail.delete", "detail.usedBy"]) {
    expect(screen.queryByText(key)).not.toBeInTheDocument();
  }
});
