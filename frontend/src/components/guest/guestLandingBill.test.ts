import {
  guestBillAmountDue,
  guestBillStatusKey,
  guestLandingBillPresentation,
} from "./guestLandingBill";
import en from "@/i18n/guest-messages/en.json";

describe("guestLandingBillPresentation", () => {
  it("shows remaining due and partial status for a half-paid bill", () => {
    const view = guestLandingBillPresentation({
      total_amount: 36.08,
      paid_amount: 18.04,
      status: "partial",
    });
    expect(view.amount).toBeCloseTo(18.04);
    expect(view.statusKey).toBe("partial");
  });

  it("keeps the gross total and Open for an unpaid open bill", () => {
    const view = guestLandingBillPresentation({
      total_amount: 36.08,
      paid_amount: 0,
      status: "open",
    });
    expect(view.amount).toBeCloseTo(36.08);
    expect(view.statusKey).toBe("open");
  });

  it("keeps an open bill without dishes open, not paid", () => {
    expect(
      guestLandingBillPresentation({
        total_amount: 0,
        paid_amount: 0,
        status: "open",
      }),
    ).toEqual({ amount: 0, statusKey: "open" });
  });

  it("owes nothing on a paid bill that was partly refunded", () => {
    const bill = { total_amount: 50, paid_amount: 45, status: "paid" };
    expect(guestLandingBillPresentation(bill)).toEqual({
      amount: 0,
      statusKey: "paid",
    });
    expect(guestBillAmountDue({ ...bill, status: "partial" })).toBe(5);
  });

  it.each(["open", "partial", "paid", "closed", "voided", "abandoned"])(
    "has a guest label for a bill that is %s",
    (status) => {
      expect(en.bill.billStatus).toHaveProperty(guestBillStatusKey(status));
      const { statusKey } = guestLandingBillPresentation({
        total_amount: 20,
        paid_amount: 0,
        status,
      });
      expect(en.bill.billStatus).toHaveProperty(statusKey);
    },
  );
});
