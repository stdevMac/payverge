/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import { BillFilters } from "../BillFilters";

function Host({ today }: { today: string }) {
  const [from, setFrom] = React.useState("");
  const [to, setTo] = React.useState("");
  return (
    <>
      <output>{`${from}|${to}`}</output>
      <BillFilters
        searchQuery=""
        onSearchChange={jest.fn()}
        dateFrom={from}
        onDateFromChange={setFrom}
        dateTo={to}
        onDateToChange={setTo}
        onReset={jest.fn()}
        tString={(key) => key}
        collapseIdleDates
        today={today}
      />
    </>
  );
}
const chip = (key: string) =>
  screen.getByRole("button", { name: `filters.${key}` });

// 2026-12-24 is a Thursday, 2026-12-27 a Sunday and 2027-01-01 a Friday.
it.each([
  ["today", "2026-12-24", "2026-12-24|2026-12-24"],
  ["yesterday", "2027-01-01", "2026-12-31|2026-12-31"],
  ["thisWeek", "2026-12-24", "2026-12-21|2026-12-24"],
  ["thisWeek", "2026-12-27", "2026-12-21|2026-12-27"],
])("sets %s on %s", (key, today, range) => {
  render(<Host today={today} />);
  fireEvent.click(chip(key));
  expect(screen.getByRole("status")).toHaveTextContent(range);
  expect(chip(key)).toHaveAttribute("aria-pressed", "true");
  // The date fields stay folded away until they are asked for.
  expect(screen.getByTestId("bill-filters-dates")).toHaveClass("hidden");
  fireEvent.click(chip(key));
  expect(screen.getByRole("status")).toHaveTextContent(/^\|$/);
});
