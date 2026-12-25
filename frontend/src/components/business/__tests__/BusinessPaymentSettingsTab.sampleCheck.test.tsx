/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import "@testing-library/jest-dom";
import BusinessPaymentSettingsTab from "../BusinessPaymentSettingsTab";

jest.mock("@/contexts/ToastContext", () => ({
  useToast: () => ({ showSuccess: jest.fn(), showError: jest.fn() }),
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

const profile = {
  settlement_address: "",
  tipping_address: "",
  tax_rate: 10,
  service_fee_rate: 5,
  tax_inclusive: false,
  service_inclusive: false,
};

describe("BusinessPaymentSettingsTab — sample check preview (#266)", () => {
  it("renders effective-date disclosure and a $100 sample check total", () => {
    render(
      <BusinessPaymentSettingsTab
        profile={profile}
        handleInputChange={jest.fn()}
      />,
    );

    expect(screen.getByTestId("fee-effective-date")).toBeInTheDocument();
    expect(screen.getByTestId("sample-check-preview")).toBeInTheDocument();
    // $100 + 10% tax + 5% service = $115.00
    expect(screen.getByText("$115.00")).toBeInTheDocument();
    expect(screen.getByText("$100.00")).toBeInTheDocument();
  });

  it.each([
    ["EUR", "€115.00"],
    ["JPY", "¥115"],
  ])("shows the sample check in %s", (currencyCode, total) => {
    render(
      <BusinessPaymentSettingsTab
        profile={profile}
        currencyCode={currencyCode}
        handleInputChange={jest.fn()}
      />,
    );
    const preview = screen.getByTestId("sample-check-preview");
    expect(preview).toHaveTextContent(total);
    expect(preview).not.toHaveTextContent("$");
  });

  it.each([true, false])(
    "says the bill does not change when the inclusive switches are %s",
    (on) => {
      render(
        <BusinessPaymentSettingsTab
          profile={{ ...profile, tax_inclusive: on, service_inclusive: on }}
          handleInputChange={jest.fn()}
        />,
      );
      expect(screen.getByText("businessSettings.payment.taxInclusiveNote")).toBeVisible();
      expect(
        screen.getByText("businessSettings.payment.serviceFeeInclusiveNote"),
      ).toBeVisible();
    },
  );
});

describe("BusinessPaymentSettingsTab rate fields", () => {
  const onChange = jest.fn();
  const Harness = () => {
    const [value, setValue] = React.useState(profile);
    return (
      <>
        <button onClick={() => setValue({ ...value, tax_rate: 21 })}>load</button>
        <BusinessPaymentSettingsTab
          profile={value}
          handleInputChange={(field, next) => {
            onChange(field, next);
            setValue((prev) => ({ ...prev, [field]: next }));
          }}
        />
      </>
    );
  };
  const field = (name: string) =>
    screen.getByRole("textbox", { name: new RegExp(`payment.${name}RateLabel`) });

  beforeEach(() => onChange.mockClear());

  it.each([
    ["tax", "tax_rate"],
    ["serviceFee", "service_fee_rate"],
  ])("accepts a decimal comma in %s", (name, key) => {
    render(<Harness />);
    const input = field(name);
    for (const text of ["8", "8,", "8,8", "8,87", "8,875"]) {
      fireEvent.change(input, { target: { value: text } });
      expect(input).toHaveValue(text);
    }
    fireEvent.blur(input);
    expect(onChange).toHaveBeenLastCalledWith(key, 8.875);
  });

  it.each(["", "abc", "900"])("marks %p as invalid and keeps it", (typed) => {
    render(<Harness />);
    fireEvent.change(field("tax"), { target: { value: typed } });
    fireEvent.blur(field("tax"));
    expect(field("tax")).toHaveValue(typed);
    expect(screen.getByText(/payment.rateOutOfRange/)).toBeInTheDocument();
    if (typed !== "900") {
      expect(onChange).toHaveBeenLastCalledWith("tax_rate", Number.NaN);
    }
  });

  it("shows the rate that was loaded over what was typed", () => {
    render(<Harness />);
    fireEvent.change(field("tax"), { target: { value: "abc" } });
    fireEvent.click(screen.getByText("load"));
    expect(field("tax")).toHaveValue("21");
  });
});
