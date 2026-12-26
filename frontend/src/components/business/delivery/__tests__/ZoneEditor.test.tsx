/** @jest-environment jsdom */
import React from "react";
import { render, screen, fireEvent } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ZoneEditor } from "../ZoneEditor";
import { asDollars } from "@/types/money";
import type { DeliveryZoneDto } from "@/api/delivery";

const t = (k: string) => k;

const baseZone: DeliveryZoneDto = {
  id: 1,
  name: "Downtown",
  delivery_fee: asDollars(4),
  minimum_order_amount: asDollars(15),
  estimated_time: 30,
  priority: 1,
  cutoff_buffer_minutes: 5,
  is_active: true,
  boundaries: {
    postal_codes: ["10001", "10002"],
    cities: ["New York"],
  },
};

describe("ZoneEditor", () => {
  it.each(["priority", "estimatedTime", "cutoffBuffer"] as const)(
    "reads 1.440 typed key by key in %s as 1440",
    async (field) => {
      const user = userEvent.setup();
      let saved = baseZone;
      function Harness() {
        const [zone, setZone] = React.useState(baseZone);
        saved = zone;
        return <ZoneEditor zone={zone} onChange={setZone} tString={t} />;
      }
      render(<Harness />);
      const input = screen.getByLabelText(`focused.zones.${field}`);
      await user.clear(input);
      await user.type(input, "1.440");
      expect(input).toHaveValue("1.440");
      await user.tab();
      expect(input).toHaveValue("1440");
      expect(
        {
          priority: saved.priority,
          estimatedTime: saved.estimated_time,
          cutoffBuffer: saved.cutoff_buffer_minutes,
        }[field],
      ).toBe(1440);
    },
  );

  it("renders form fields with zone values", () => {
    const { container } = render(
      <ZoneEditor zone={baseZone} onChange={jest.fn()} tString={t} />,
    );
    const inputs = container.querySelectorAll("input");
    const values = Array.from(inputs).map((i) => i.value);
    expect(values).toContain("Downtown");
    expect(values).toContain("4");
    expect(values).toContain("15");
    expect(values).toContain("30");
    expect(values).toContain("1");
  });

  it("renders postal codes as comma-joined text", () => {
    const { container } = render(
      <ZoneEditor zone={baseZone} onChange={jest.fn()} tString={t} />,
    );
    const inputs = container.querySelectorAll("input");
    const values = Array.from(inputs).map((i) => i.value);
    expect(values.some((v) => v.includes("10001"))).toBe(true);
  });

  it("fires onChange when name is updated", () => {
    const onChange = jest.fn();
    render(<ZoneEditor zone={baseZone} onChange={onChange} tString={t} />);
    const nameInput = screen.getByDisplayValue("Downtown");
    fireEvent.change(nameInput, { target: { value: "Midtown" } });
    expect(onChange).toHaveBeenCalledWith(
      expect.objectContaining({ name: "Midtown" }),
    );
  });

  it("fires onChange when is_active switch is toggled", async () => {
    const user = userEvent.setup();
    const onChange = jest.fn();
    render(<ZoneEditor zone={baseZone} onChange={onChange} tString={t} />);
    const toggle = screen.getByRole("switch");
    await user.click(toggle);
    expect(onChange).toHaveBeenCalledWith(
      expect.objectContaining({ is_active: false }),
    );
  });

  it("fires onChange when delivery_fee changes", async () => {
    const user = userEvent.setup();
    const onChange = jest.fn();
    render(<ZoneEditor zone={baseZone} onChange={onChange} tString={t} />);
    const feeInput = screen.getByDisplayValue("4") as HTMLInputElement;
    await user.clear(feeInput);
    await user.type(feeInput, "6");
    fireEvent.blur(feeInput);
    expect(onChange).toHaveBeenCalledWith(
      expect.objectContaining({ delivery_fee: 6 }),
    );
  });

  it.each([
    ["zone-delivery-fee", "delivery_fee", "zone-minimum-order"],
    ["zone-minimum-order", "minimum_order_amount", "zone-delivery-fee"],
  ] as const)("reports %s while typing, and formats it only on leaving", (id, key, otherId) => {
    let current = -1;
    const Form = () => {
      const [zone, setZone] = React.useState({ ...baseZone, [key]: asDollars(40) });
      current = zone[key];
      return <ZoneEditor zone={zone} onChange={(z) => setZone({ ...zone, ...z })} tString={t} />;
    };
    render(<Form />);
    const field = screen.getByTestId(id);
    const other = screen.getByTestId(otherId);
    const type = (value: string, amount: number) => {
      fireEvent.change(field, { target: { value } });
      expect(field).toHaveValue(value);
      expect(current).toBe(amount);
    };
    // An unreadable amount in the other field is not wiped by typing here.
    fireEvent.change(other, { target: { value: "1x" } });
    // Unreadable: the amount from before. Emptied: 0, as shown on leaving.
    type("4", 4);
    type("x", 40);
    type("", 0);
    type("12.", 12);
    type("12.05", 12.05);
    type("12.50", 12.5);
    fireEvent.blur(field);
    expect(field).toHaveValue("12.5");
    expect(current).toBe(12.5);
    expect(other).toHaveValue("1x");
  });

  it("keeps commas while typing, and reports the codes at once", () => {
    const onChange = jest.fn();
    render(<ZoneEditor zone={baseZone} onChange={onChange} tString={t} />);
    const postal = screen.getByDisplayValue("10001, 10002") as HTMLInputElement;

    // Mid-type with a trailing comma — must not normalize yet (old path
    // ate the comma by immediately textToArray → join).
    fireEvent.change(postal, { target: { value: "10001, 10002," } });
    expect(postal.value).toBe("10001, 10002,");
    expect(onChange).toHaveBeenLastCalledWith(
      expect.objectContaining({
        boundaries: expect.objectContaining({
          postal_codes: ["10001", "10002"],
        }),
      }),
    );
  });
});
