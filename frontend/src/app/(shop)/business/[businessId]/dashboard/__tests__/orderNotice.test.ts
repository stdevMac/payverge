import type { Order } from "@/api/orders";
import { noteOwnAction } from "@/lib/ownActions";
import { orderNotice, readyTables } from "../orderNotice";

const order = (over: Record<string, unknown> = {}) =>
  ({
    id: 7,
    status: "in_kitchen",
    items: JSON.stringify([
      { id: "a", menu_item_name: "Fries", quantity: 2, price: 1, options: [] },
    ]),
    bill: { id: 1, table_id: 3, table: { name: "Mesa 3" } },
    ...over,
  }) as unknown as Order;

it("tells that food is ready, with the dishes", () => {
  expect(orderNotice(order(), { status: "ready" })).toMatchObject({
    kind: "ready",
    dishes: "2x Fries",
  });
});

it("tells why the kitchen cancelled", () => {
  expect(
    orderNotice(order(), {
      status: "cancelled",
      cancelled_by: "staff:4",
      reason: " No hay papas ",
    }),
  ).toMatchObject({ kind: "cancelled", reason: "No hay papas" });
});

it("is quiet when there is no news for this screen", () => {
  // Never seen here, or already changed here by the person themselves.
  expect(orderNotice(undefined, { status: "ready" })).toBeNull();
  expect(
    orderNotice(order({ status: "ready" }), { status: "ready" }),
  ).toBeNull();
  // The guest took it back before anybody accepted it.
  expect(
    orderNotice(order({ status: "pending" }), {
      status: "cancelled",
      cancelled_by: "guest",
    }),
  ).toBeNull();
  expect(orderNotice(order(), { status: "delivered" })).toBeNull();
});

it("does not tell people about their own cancel", () => {
  noteOwnAction("cancel", 8);
  expect(orderNotice(order({ id: 8 }), { status: "cancelled" })).toBeNull();
});

it("finds the tables with food at the pass", () => {
  expect([
    ...readyTables({
      1: [order({ status: "ready" })],
      2: [order({ bill: { id: 2, table_id: 4 } })],
      3: [order({ status: "ready", bill: { id: 3 } })],
      4: undefined,
    }),
  ]).toEqual([3]);
});
