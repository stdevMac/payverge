import type { Order } from "@/api/orders";
import {
  KITCHEN_TICKET_IDENTITY_SEP,
  kitchenTicketIdentityText,
  orderLocationLabel,
} from "./kitchenTicketIdentity";

describe("kitchenTicketIdentityText", () => {
  it("keeps order number and Spanish bill label as separate tokens (#775)", () => {
    expect(
      kitchenTicketIdentityText("G86-36604192", "Cuenta n.º 1132"),
    ).toBe("#G86-36604192 · Cuenta n.º 1132");
    expect(KITCHEN_TICKET_IDENTITY_SEP).toBe(" · ");
    expect(
      kitchenTicketIdentityText("G86-36604192", "Cuenta n.º 1132"),
    ).not.toContain("36604192Cuenta");
  });
});

describe("orderLocationLabel", () => {
  const labels = { table: "Mesa", counter: "Mostrador", delivery: "Delivery" };
  const at = (bill: unknown, delivery?: unknown) =>
    orderLocationLabel({ bill, delivery } as Pick<Order, "bill" | "delivery">, labels);

  it("names the table, the counter or delivery", () => {
    expect(at({ id: 1, table_id: 36, table: { name: "Table 1" } })).toBe("Mesa 1");
    expect(at({ id: 1, table_id: 0, counter_id: 2 })).toBe("Mostrador");
    expect(at({ id: 1, table_id: 0 })).toBe("Delivery");
    expect(at(undefined, { delivery_id: 1 })).toBe("Delivery");
  });

  it("does not guess when a live event carries no bill or no table name", () => {
    expect(at(undefined)).toBeNull();
    // The zero-value bill of an order.created event.
    expect(at({ id: 0, table_id: 0, table: { name: "" } })).toBeNull();
    // A database id is not a table number.
    expect(at({ id: 5, table_id: 36 })).toBeNull();
  });
});
