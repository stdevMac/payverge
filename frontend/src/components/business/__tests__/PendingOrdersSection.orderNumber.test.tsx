/** @jest-environment jsdom */
/** K-8: "Order #" must come from i18n, not a hardcoded English literal. */
import React from "react";
import { render, screen } from "@testing-library/react";

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
}));
jest.mock("../operational-alerts/OperationalAlertClaimStatus", () => ({
  __esModule: true,
  default: () => null,
}));

import { PendingOrdersSection } from "../PendingOrdersSection";
import type { Order } from "@/api/orders";

const order: Order = {
  id: 1,
  bill_id: 10,
  business_id: 1,
  order_number: "ORD-001",
  status: "pending",
  items: JSON.stringify([
    {
      menu_item_name: "Burger",
      quantity: 1,
      price: 10,
      subtotal: 10,
      options: [],
      special_requests: "",
    },
  ]),
  currency: "USD",
  created_at: new Date().toISOString(),
  updated_at: new Date().toISOString(),
} as Order;

it("renders the order heading through tString, with no hardcoded 'Order #'", () => {
  render(
    <PendingOrdersSection
      orders={{ 10: [order] }}
      actionLoading={null}
      onApproveOrder={jest.fn()}
      onRejectOrder={jest.fn()}
      tString={(key: string) => key}
    />,
  );

  expect(screen.queryByText(/Order #/)).not.toBeInTheDocument();
  expect(screen.getByText("orderNumber")).toBeInTheDocument();
});

it("uses an AA-contrast foreground for the light cancel action", () => {
  render(
    <PendingOrdersSection
      orders={{ 10: [order] }}
      actionLoading={null}
      onApproveOrder={jest.fn()}
      onRejectOrder={jest.fn()}
      tString={(key: string) => key}
    />,
  );

  expect(screen.getByRole("button", { name: "cancelOrder" })).toHaveClass(
    "!text-rose-700",
  );
});

const labels: Record<string, string> = {
  table: "Mesa",
  counter: "Mostrador",
  delivery: "Delivery",
  orderNumber: "Pedido #{orderNumber}",
  billNumber: "Cuenta",
};

function renderOrder(overrides: Record<string, unknown>) {
  return render(
    <PendingOrdersSection
      compact
      orders={{ 10: [{ ...order, ...overrides } as unknown as Order] }}
      actionLoading={null}
      onApproveOrder={jest.fn()}
      onRejectOrder={jest.fn()}
      tString={(key: string) => labels[key] ?? key}
    />,
  );
}

it.each([
  ["Mesa 1", { bill: { id: 10, table_id: 36, table: { name: "Table 1" } } }],
  ["Mostrador", { bill: { id: 10, table_id: 0, counter_id: 2 } }],
  ["Delivery", { bill: { id: 10, table_id: 0 } }],
])("leads with %s and keeps the order number below", (place, overrides) => {
  renderOrder(overrides);
  expect(screen.getByTestId("pending-order-number")).toHaveTextContent(place);
  expect(screen.getByText("Pedido #ORD-001")).toBeInTheDocument();
});

it("lists every dish with its paid extras, and hides only the automatic note", () => {
  const line = (name: string, extra: object = {}) => ({
    menu_item_name: name,
    quantity: 1,
    price: 10,
    subtotal: 10,
    options: [],
    special_requests: "",
    ...extra,
  });
  const bill = { id: 10, table_id: 36, table: { name: "Table 1" } };
  const items = JSON.stringify([
    line("Burger", {
      options: [{ id: "a", name: "Bacon", price_change: 2 }],
      special_requests: "no onions",
    }),
    line("Fries"),
    line("Soup"),
    line("Cola"),
  ]);
  const { unmount } = renderOrder({
    bill,
    items,
    notes: "Mesa 1 - Initial Order",
  });
  expect(screen.getByText("+ Bacon (+$2.00)")).toBeInTheDocument();
  expect(screen.getByText('"no onions"')).toBeInTheDocument();
  expect(screen.getByText("Cola")).toBeInTheDocument();
  expect(screen.queryByText(/notesLabel/)).not.toBeInTheDocument();
  unmount();

  renderOrder({ bill, items, notes: "Nut allergy" });
  expect(screen.getByText("Nut allergy")).toBeInTheDocument();
});
