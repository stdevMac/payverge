import { getGuestSlotState } from "../guestSlotState";

describe("getGuestSlotState", () => {
  it("is open when tables are available", () => {
    expect(
      getGuestSlotState({ available_tables: 2, reason_code: "available" }, true),
    ).toBe("open");
  });

  it("offers the waitlist for fully-booked slots when enabled", () => {
    expect(
      getGuestSlotState(
        { available_tables: 0, reason_code: "covers_limit" },
        true,
      ),
    ).toBe("waitlist");
  });

  it("never offers the waitlist for slots inside the advance window", () => {
    expect(
      getGuestSlotState(
        { available_tables: 0, reason_code: "outside_advance_window" },
        true,
      ),
    ).toBe("unavailable");
  });

  it("never offers the waitlist for slots too close to closing — the backend rejects them outright", () => {
    // outside_operating_window slots fail window validation BEFORE the
    // waitlist fallback, so offering them as waitlist-selectable would
    // guarantee a rejected submission.
    expect(
      getGuestSlotState(
        { available_tables: 0, reason_code: "outside_operating_window" },
        true,
      ),
    ).toBe("unavailable");
  });

  it("never offers the waitlist for slots past the booking horizon", () => {
    expect(
      getGuestSlotState(
        { available_tables: 0, reason_code: "reservation_max_advance" },
        true,
      ),
    ).toBe("unavailable");
  });

  it("is unavailable when the waitlist is off", () => {
    expect(
      getGuestSlotState(
        { available_tables: 0, reason_code: "covers_limit" },
        false,
      ),
    ).toBe("unavailable");
  });
});
