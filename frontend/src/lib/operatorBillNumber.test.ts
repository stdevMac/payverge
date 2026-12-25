import {
  isOpaqueBillNumber,
  operatorBillDisplayNumber,
  operatorBillSupportId,
  operatorTenderLabel,
  orderBillNumber,
  receiptBillNumber,
  stripDemoBillPrefix,
} from "./operatorBillNumber";

describe("operatorBillNumber", () => {
  it("strips DEMO- prefixes so operator surfaces never show them", () => {
    expect(stripDemoBillPrefix("DEMO-B2-0d60c280-49f")).toBe("B2-0d60c280-49f");
    expect(stripDemoBillPrefix("#DEMO-1001")).toBe("1001");
    expect(stripDemoBillPrefix("demo-abc")).toBe("abc");
  });

  it("prefers non-opaque bill_number and falls back to sequential id", () => {
    expect(operatorBillDisplayNumber({ id: 42, bill_number: "1001" })).toBe(
      "1001",
    );
    expect(operatorBillDisplayNumber({ id: 42, bill_number: "" })).toBe("42");
    expect(operatorBillDisplayNumber({ id: 7, bill_number: null })).toBe("7");
    expect(
      operatorBillDisplayNumber({ id: 9, bill_number: "DEMO-SEQ-12" }),
    ).toBe("SEQ-12");
  });

  it("shows the venue's own number before anything else", () => {
    const bill = { id: 7315, display_number: 42, bill_number: "B2-0d60c280-49f" };
    expect(operatorBillDisplayNumber(bill)).toBe("42");
    expect(operatorBillSupportId(bill)).toBe("42");
    expect(operatorTenderLabel({ ...bill, participant_name: "Ana" })).toBe("#42");
    expect(
      receiptBillNumber({ bill_id: 7315, bill_display_number: 42 }),
    ).toBe("42");
    expect(orderBillNumber({ bill_id: 7315, bill })).toBe("42");
  });

  // Another bill of the venue can have number 42, so the id of a bill without
  // a number of its own must not be shown as one.
  it("shows the stored reference, not the id, on a bill without a number", () => {
    expect(
      operatorBillDisplayNumber({ id: 42, bill_number: "B2-0d60c280-49f" }),
    ).toBe("B2-0d60c280-49f");
    expect(
      operatorBillDisplayNumber({ id: 7, bill_number: "DEMO-B1-deadbeefcafe" }),
    ).toBe("B1-deadbeefcafe");
  });

  it("exposes a support id for copy-to-clipboard without DEMO-", () => {
    expect(
      operatorBillSupportId({ id: 1, bill_number: "DEMO-B1-deadbeefcafe" }),
    ).toBe("B1-deadbeefcafe");
    expect(operatorBillSupportId({ id: 99, bill_number: "" })).toBe("99");
  });

  it("flags opaque UUID-fragment bill numbers", () => {
    expect(isOpaqueBillNumber("B2-0d60c280-49f")).toBe(true);
    expect(isOpaqueBillNumber("1001")).toBe(false);
    expect(isOpaqueBillNumber("B-42")).toBe(false);
    expect(isOpaqueBillNumber("PENDING-2")).toBe(true);
  });

  // R2-10: tender rows (unassigned cash) identify themselves by bill number,
  // by the person who paid, or only by an internal id. Routing them through
  // operatorBillDisplayNumber dropped both the decorative "#" and the
  // participant-name rung, so a row with a bill_id but no bill_number showed a
  // bare internal number.
  describe("operatorTenderLabel (R2-10)", () => {
    it("prefers a readable bill number and keeps the decorative #", () => {
      expect(
        operatorTenderLabel({
          id: 10,
          bill_number: "B-10",
          participant_name: "Cash",
        }),
      ).toBe("#B-10");
      expect(
        operatorTenderLabel({ id: 9, bill_number: "DEMO-1001" }),
      ).toBe("#1001");
    });

    it("falls back to the participant name before any internal id", () => {
      expect(
        operatorTenderLabel({
          id: 10,
          bill_number: "",
          participant_name: "Ana",
        }),
      ).toBe("Ana");
      expect(
        operatorTenderLabel({
          id: 10,
          bill_number: null,
          participant_name: "   Ana   ",
        }),
      ).toBe("Ana");
    });

    it("never shows an opaque UUID fragment when a name or id exists", () => {
      expect(
        operatorTenderLabel({
          id: 10,
          bill_number: "B2-0d60c280-49f",
          participant_name: "Ana",
        }),
      ).toBe("Ana");
      expect(
        operatorTenderLabel({
          id: 10,
          bill_number: "B2-0d60c280-49f",
          participant_name: "",
        }),
      ).toBe("#10");
    });

    it("falls back to #id, then to the em dash", () => {
      expect(
        operatorTenderLabel({ id: 10, bill_number: "", participant_name: "" }),
      ).toBe("#10");
      expect(
        operatorTenderLabel({ id: 0, bill_number: "", participant_name: "" }),
      ).toBe("—");
      expect(operatorTenderLabel({})).toBe("—");
    });
  });
});
