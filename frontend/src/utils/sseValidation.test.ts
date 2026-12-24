import { billEventNeedsReload, isValidOrder, isValidBill, isValidReservation } from './sseValidation';

describe('SSE event validation', () => {
  describe('isValidOrder', () => {
    it('rejects null', () => expect(isValidOrder(null)).toBe(false));
    it('rejects undefined', () => expect(isValidOrder(undefined)).toBe(false));
    it('rejects empty object', () => expect(isValidOrder({})).toBe(false));
    it('rejects object missing status', () => expect(isValidOrder({ id: 1 })).toBe(false));
    it('rejects object with string id', () => expect(isValidOrder({ id: "1", status: "pending" })).toBe(false));
    it('accepts valid order', () => expect(isValidOrder({ id: 1, status: 'pending', business_id: 1 })).toBe(true));
  });

  describe('isValidBill', () => {
    it('rejects empty object', () => expect(isValidBill({})).toBe(false));
    it('accepts valid bill', () => expect(isValidBill({ id: 1, status: 'open', total_amount: 50 })).toBe(true));
  });

  describe('isValidReservation', () => {
    it('rejects empty object', () => expect(isValidReservation({})).toBe(false));
    it('accepts valid reservation', () => expect(isValidReservation({ id: 1, customer_name: 'John' })).toBe(true));
  });
});

describe("billEventNeedsReload", () => {
  it.each([
    ["a seated table", "bill.created", { bill_id: 5, table_id: 2 }],
    [
      "a moved table",
      "bill.updated",
      { bill_id: 5, from_table_id: 1, to_table_id: 2, action: "transfer" },
    ],
    [
      "merged tables",
      "bill.updated",
      { target_bill: { id: 5, total_amount: 9 }, action: "merge" },
    ],
    ["a loyalty discount", "bill.updated", { bill_id: 5, source: "loyalty" }],
    ["a refund with only a status", "bill.updated", { bill_id: 5, status: "open" }],
  ])("reloads for %s", (_name, type, data) => {
    expect(billEventNeedsReload(type, data)).toBe(true);
  });

  it.each([
    ["a full new bill", "bill.created", { id: 5, status: "open", total_amount: 9 }],
    ["an edit with its row", "bill.updated", { bill_id: 5, bill: { total_amount: 9 } }],
    ["an edit with amounts", "bill.updated", { id: 5, total_amount: 0 }],
    ["other events", "order.created", { bill_id: 5 }],
  ])("does not reload for %s", (_name, type, data) => {
    expect(billEventNeedsReload(type, data)).toBe(false);
  });
});
