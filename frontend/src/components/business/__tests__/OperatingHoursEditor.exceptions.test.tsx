/** @jest-environment jsdom */
/** The server refuses two rows for one date, so a new row must start on a free one. */
import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";

jest.mock("@/i18n/SimpleTranslationProvider", () => {
  const actual = jest.requireActual("@/i18n/getTranslation");
  return { useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }), getTranslation: actual.getTranslation };
});

import OperatingHoursEditor from "@/components/business/OperatingHoursEditor";
import type { BusinessOperatingException } from "@/api/business";

function Harness() {
  const [rows, setRows] = React.useState<BusinessOperatingException[]>([]);
  return (
    <OperatingHoursEditor
      businessId={1}
      hours={[]}
      onHoursChange={jest.fn()}
      exceptions={rows}
      onExceptionsChange={setRows}
    />
  );
}

const dates = () =>
  screen.getAllByLabelText("Date").map((el) => (el as HTMLInputElement).value);

describe("OperatingHoursEditor closed dates", () => {
  beforeEach(() => {
    jest.useFakeTimers().setSystemTime(new Date(2026, 11, 31, 12));
  });
  afterEach(() => jest.useRealTimers());

  it("starts each new row on the next free date", () => {
    render(<Harness />);
    const add = screen.getByRole("button", { name: "Add closed date" });
    fireEvent.click(add);
    fireEvent.click(add);
    fireEvent.click(add);
    expect(dates()).toEqual(["2026-12-31", "2027-01-01", "2027-01-02"]);
  });

  it("marks a row whose date is already listed", () => {
    render(<Harness />);
    const add = screen.getByRole("button", { name: "Add closed date" });
    fireEvent.click(add);
    fireEvent.click(add);
    expect(screen.queryByText("This date is already in the list.")).toBeNull();

    fireEvent.change(screen.getAllByLabelText("Date")[1], {
      target: { value: "2026-12-31" },
    });
    expect(
      screen.getAllByText("This date is already in the list."),
    ).toHaveLength(1);
    expect(screen.getAllByLabelText("Date")[1]).toHaveAttribute(
      "aria-invalid",
      "true",
    );
  });
});
