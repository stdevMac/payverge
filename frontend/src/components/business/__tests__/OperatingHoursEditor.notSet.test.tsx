/** @jest-environment jsdom */
import React, { useState } from "react";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { BusinessOperatingHours } from "@/api/business";
import OperatingHoursEditor from "@/components/business/OperatingHoursEditor";

jest.mock("@/i18n/SimpleTranslationProvider", () => {
  const actual = jest.requireActual("@/i18n/getTranslation");
  return {
    useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
    getTranslation: actual.getTranslation,
  };
});

const onHoursChange = jest.fn();
function Harness({ initial = [] }: { initial?: BusinessOperatingHours[] }) {
  const [hours, setHours] = useState(initial);
  return (
    <OperatingHoursEditor
      businessId={1}
      hours={hours}
      onHoursChange={(next) => {
        onHoursChange(next);
        setHours(next);
      }}
    />
  );
}
const sent = () =>
  (onHoursChange.mock.lastCall[0] as BusinessOperatingHours[]).map((h) => [
    h.day_of_week,
    h.is_closed,
  ]);

beforeEach(() => jest.clearAllMocks());

it("says that no hours are saved instead of showing invented ones", () => {
  render(<Harness />);
  expect(screen.getByRole("status")).toHaveTextContent(/not saved opening hours/);
  expect(screen.getAllByText("Not set")).toHaveLength(7);
  expect(screen.queryByLabelText("Opens")).not.toBeInTheDocument();
  screen.getAllByRole("switch").forEach((s) => expect(s).not.toBeChecked());
});

it("saves only the days the owner has set", async () => {
  const user = userEvent.setup();
  render(<Harness />);
  await user.click(screen.getByRole("button", { name: "Monday Mark as closed" }));
  expect(sent()).toEqual([[1, true]]);
  expect(screen.getAllByText("Not set")).toHaveLength(6);

  await user.click(screen.getAllByRole("switch", { name: /tuesday/i })[0]);
  expect(sent()).toEqual([
    [1, true],
    [2, false],
  ]);
  expect(screen.getByLabelText("Opens")).toHaveValue("09:00");
  expect(screen.getByRole("status")).toHaveTextContent(/cannot book on them/);
});

it.each(["11–10, Daily", "Lunch + dinner", "9–5, Mon–Fri", "24/7"])(
  "sets the whole week with the %s preset",
  async (preset) => {
    render(<Harness />);
    await userEvent.click(screen.getByRole("button", { name: preset }));
    expect(new Set(sent().map(([day]) => day)).size).toBe(7);
    expect(screen.queryByRole("status")).not.toBeInTheDocument();
  },
);
