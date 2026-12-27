/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import type { BillItem } from "@/api/bills";
import { UnsentDishes } from "../UnsentDishes";

const mockCreateOrder = jest.fn();
jest.mock("@/api/orders", () => ({
  createOrder: (...a: unknown[]) => mockCreateOrder(...a),
}));
const mockToastError = jest.fn();
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: {
    success: jest.fn(),
    error: (...a: unknown[]) => mockToastError(...a),
  },
}));

const line = (over: Record<string, unknown>) =>
  ({
    id: "x",
    menu_item_id: "burger",
    name: "Burger",
    price: 10,
    quantity: 1,
    options: [],
    subtotal: 10,
    ...over,
  }) as unknown as BillItem;
const tString = (key: string) =>
  key.startsWith("unsentDishes.title") ? `${key} {count}` : key;

function open(items: BillItem[]) {
  const onSent = jest.fn();
  render(
    <UnsentDishes
      businessId={1}
      billId={99}
      items={items}
      tString={tString}
      onSent={onSent}
    />,
  );
  return onSent;
}

beforeEach(() => jest.clearAllMocks());

it("shows nothing when every dish is on an order", () => {
  open([
    line({ order_id: 4 }),
    line({ id: "d", item_type: "discount", price: -1, subtotal: -1 }),
  ]);
  expect(screen.queryByTestId("bill-unsent-dishes")).toBeNull();
});

it("sends only the dishes without an order, as lines the bill already has", async () => {
  mockCreateOrder.mockResolvedValue({});
  const onSent = open([
    line({ id: "a", order_id: 4 }),
    line({ id: "b", quantity: 2, options: [{ id: "o", name: "Rare" }] }),
    line({
      id: "c",
      name: "Combo",
      menu_item_id: "bundle:3",
      item_type: "bundle",
      bundle_id: 3,
    }),
    line({ id: "e", item_type: "bundle_item", parent_bundle_id: 3, price: 0 }),
    line({ id: "d", item_type: "discount", price: -1, subtotal: -1 }),
  ]);
  expect(screen.getByText("unsentDishes.title 3")).toBeInTheDocument();
  const button = screen.getByText("unsentDishes.send");
  fireEvent.click(button);
  fireEvent.click(button);
  await waitFor(() => expect(onSent).toHaveBeenCalledTimes(1));
  expect(mockCreateOrder).toHaveBeenCalledTimes(1);
  expect(mockCreateOrder.mock.calls[0][1]).toEqual({
    bill_id: 99,
    items_on_bill: true,
    items: [
      expect.objectContaining({
        menu_item_id: "burger",
        quantity: 2,
        options: [{ id: "o", name: "Rare" }],
      }),
      expect.objectContaining({ item_type: "bundle", bundle_id: 3 }),
    ],
  });
});

it.each([
  [
    { response: { status: 409, data: { code: "order_items_not_on_bill" } } },
    "changed",
  ],
  [{ response: { status: 400, data: {} } }, "refused"],
  [new Error("Network Error"), "unclear"],
])("says what happened and reloads the bill", async (error, message) => {
  mockCreateOrder.mockRejectedValue(
    error instanceof Error ? error : { isAxiosError: true, ...error },
  );
  const onSent = open([line({})]);
  fireEvent.click(screen.getByText("unsentDishes.send"));
  await waitFor(() => expect(onSent).toHaveBeenCalled());
  expect(mockToastError).toHaveBeenCalledWith(`unsentDishes.${message}`);
});
