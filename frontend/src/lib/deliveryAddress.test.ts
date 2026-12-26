import { deliveryAddressText } from "./deliveryAddress";

const address = {
  street: "Calle Mayor 5",
  apartment: " ",
  city: "Madrid",
  state: "",
  postal_code: "28013",
  country: "ES",
  formatted_address: "Calle Mayor 5, Madrid, 28013, ES",
};

describe("deliveryAddressText", () => {
  it("names the country in the language of the page, not its code", () => {
    expect(deliveryAddressText(address, "es")).toBe("Calle Mayor 5, Madrid, 28013, España");
    expect(deliveryAddressText(address)).toBe("Calle Mayor 5, Madrid, 28013, Spain");
  });

  it("falls back to the stored line for an address without its parts", () => {
    expect(deliveryAddressText({ formatted_address: "Somewhere 1" })).toBe("Somewhere 1");
    expect(deliveryAddressText(null)).toBe("");
  });
});
