/** @jest-environment jsdom */
import React from "react";
import { render, screen, fireEvent } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import ContactEditor from "@/components/business/ContactEditor";

// A passthrough t that returns the key's leaf so labels are findable by text.
const t = (key: string) => {
  const leaf = key.split(".").pop() || key;
  const map: Record<string, string> = {
    phoneNumber: "Phone Number",
    websiteUrl: "Website URL",
    streetAddress: "Street Address",
    city: "City",
    state: "State/Province",
    postalCode: "Postal Code",
    country: "Country",
    instagram: "Instagram",
    facebook: "Facebook",
  };
  return map[leaf] || leaf;
};

const baseProps = {
  phone: "",
  website: "",
  address: { street: "", city: "", state: "", postal_code: "", country: "" },
  socialMedia: {},
  onPhoneChange: jest.fn(),
  onWebsiteChange: jest.fn(),
  onAddressChange: jest.fn(),
  onSocialChange: jest.fn(),
  t,
};

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
}));

const withCountry = (country: string) => (
  <ContactEditor
    {...baseProps}
    address={{ ...baseProps.address, country }}
  />
);

describe("ContactEditor country", () => {
  beforeEach(() => jest.clearAllMocks());
  const field = () => screen.getByRole("combobox", { name: /country/i });

  it.each([
    ["AR", "Argentina"],
    ["Argentina", "Argentina"],
    ["españa", "Spain"],
    ["Narnia", "Narnia"],
  ])("shows a saved %s as %s and leaves it alone", (saved, shown) => {
    render(withCountry(saved));
    expect(field()).toHaveValue(shown);
    expect(baseProps.onAddressChange).not.toHaveBeenCalled();
  });

  it("stores the picked country's code", async () => {
    render(withCountry("Narnia"));
    const input = field();
    await userEvent.clear(input);
    await userEvent.type(input, "Urug");
    await userEvent.click(await screen.findByRole("option", { name: "Uruguay" }));
    expect(baseProps.onAddressChange).toHaveBeenLastCalledWith("country", "UY");
  });

  it("follows a venue that loads late", () => {
    const { rerender } = render(withCountry(""));
    rerender(withCountry("UY"));
    expect(field()).toHaveValue("Uruguay");
  });
});

it("says in Spanish what is wrong with a social link", () => {
  const { getTranslation } = jest.requireActual("@/i18n/getTranslation");
  render(
    <ContactEditor
      {...baseProps}
      t={(key) => getTranslation(`businessSettings.${key}`, "es")}
      socialMedia={{
        instagram: "https://facebook.com/bodegon",
        facebook: "facebook.com/profile.php",
        tiktok: "mi bodegón",
      }}
    />,
  );
  expect(
    screen.getByText("Esta dirección es de Facebook. Ponla en el campo de Facebook."),
  ).toBeInTheDocument();
  expect(screen.getByText(/no dice qué página abrir/)).toBeInTheDocument();
  expect(screen.getByText(/TikTok no admite este nombre/)).toBeInTheDocument();
});

describe("ContactEditor", () => {
  beforeEach(() => jest.clearAllMocks());

  it("fires onPhoneChange / onWebsiteChange with the typed value", () => {
    render(<ContactEditor {...baseProps} />);
    fireEvent.change(screen.getByRole("textbox", { name: /phone/i }), { target: { value: "+1555" } });
    expect(baseProps.onPhoneChange).toHaveBeenCalledWith("+1555");
    fireEvent.change(screen.getByRole("textbox", { name: /website/i }), { target: { value: "https://x.test" } });
    expect(baseProps.onWebsiteChange).toHaveBeenCalledWith("https://x.test");
  });

  it("fires onAddressChange with the field key + value", () => {
    render(<ContactEditor {...baseProps} />);
    fireEvent.change(screen.getByRole("textbox", { name: /street/i }), { target: { value: "1 A St" } });
    expect(baseProps.onAddressChange).toHaveBeenCalledWith("street", "1 A St");
  });

  it("fires onSocialChange with the platform + value", () => {
    render(<ContactEditor {...baseProps} />);
    fireEvent.change(screen.getByRole("textbox", { name: /instagram/i }), { target: { value: "mycafe" } });
    expect(baseProps.onSocialChange).toHaveBeenCalledWith("instagram", "mycafe");
  });

  it("normalizes a full URL paste to a bare handle on input", () => {
    render(<ContactEditor {...baseProps} />);
    fireEvent.change(screen.getByRole("textbox", { name: /facebook/i }), {
      target: { value: "https://www.facebook.com/payverge/" },
    });
    expect(baseProps.onSocialChange).toHaveBeenCalledWith("facebook", "payverge");
  });

  it("normalizes @handles and host/path forms on input", () => {
    render(<ContactEditor {...baseProps} />);
    fireEvent.change(screen.getByRole("textbox", { name: /instagram/i }), {
      target: { value: "@mycafe" },
    });
    expect(baseProps.onSocialChange).toHaveBeenCalledWith("instagram", "mycafe");
  });

  it("renders a dirty full-URL stored value as the bare handle", () => {
    render(
      <ContactEditor
        {...baseProps}
        socialMedia={{ facebook: "https://www.facebook.com/payverge/" }}
      />,
    );
    expect(screen.getByRole("textbox", { name: /facebook/i })).toHaveValue("payverge");
  });
});
