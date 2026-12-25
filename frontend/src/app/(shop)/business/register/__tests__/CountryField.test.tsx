/** @jest-environment jsdom */
import { useState } from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { CountryField } from "../_CountryField";

globalThis.ResizeObserver ??= class {
  observe() {}
  unobserve() {}
  disconnect() {}
} as unknown as typeof ResizeObserver;

const REQUIRED = "businessInfo.fields.country.required";

function Harness({ initial = "AR" }: { initial?: string }) {
  const [value, setValue] = useState(initial);
  return (
    <>
      <CountryField
        value={value}
        onChange={setValue}
        showMissing={false}
        isDisabled={false}
        locale="en"
        inputRef={null}
        t={(key) => key}
      />
      <output>{value}</output>
      <button type="button">elsewhere</button>
    </>
  );
}

it("replaces the chosen country when someone taps the field and types", async () => {
  const user = userEvent.setup();
  render(<Harness />);
  const field = screen.getByRole("combobox");
  expect(field).toHaveValue("Argentina");
  await user.click(field);
  await user.keyboard("Uru");
  expect(field).toHaveValue("Uru");
});

it("keeps what is being typed when the page scrolls", async () => {
  const user = userEvent.setup();
  render(<Harness />);
  const field = screen.getByRole("combobox");
  await user.click(field);
  await user.keyboard("Uru");
  act(() => {
    fireEvent.scroll(document.body);
    fireEvent.scroll(window);
  });
  expect(field).toHaveValue("Uru");
  expect(field).toHaveAttribute("aria-expanded", "true");
});

it("asks for the country only after the field is left", async () => {
  const user = userEvent.setup();
  render(<Harness />);
  await user.clear(screen.getByRole("combobox"));
  expect(screen.queryByText(REQUIRED)).toBeNull();
  await user.tab();
  // Not Afghanistan, the first row of the list.
  expect(screen.getByRole("status")).toBeEmptyDOMElement();
  expect(await screen.findByText(REQUIRED)).toBeInTheDocument();
});
