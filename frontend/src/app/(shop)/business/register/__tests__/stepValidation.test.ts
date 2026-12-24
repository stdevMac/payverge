import { isValidEmail, missingFields } from "../_stepValidation";

describe("registration form validation", () => {
  const complete = {
    name: "Café Rio",
    business_type: "cafe",
    owner_name: "Mara",
    email: "owner@example.com",
    address: { country: "AR" },
  };
  const signedIn = { signedIn: true };

  it("accepts a filled form", () => {
    expect(missingFields(complete, signedIn)).toEqual([]);
  });

  it("requires a country (it would silently default to USD/UTC)", () => {
    for (const address of [{ country: "" }, { country: "   " }, undefined]) {
      expect(missingFields({ ...complete, address }, signedIn)).toEqual([
        "country",
      ]);
    }
  });

  it("requires the name, the type and the contact details", () => {
    expect(missingFields({ ...complete, name: " " }, signedIn)).toEqual(["name"]);
    expect(
      missingFields({ ...complete, business_type: "" }, signedIn),
    ).toEqual(["business_type"]);
    expect(missingFields({ ...complete, owner_name: "" }, signedIn)).toEqual([
      "owner_name",
    ]);
    expect(
      missingFields({ ...complete, email: "not-an-email" }, signedIn),
    ).toEqual(["email"]);
  });

  it("lists what is missing in the order of the form", () => {
    expect(missingFields({ name: "" }, signedIn)).toEqual([
      "name",
      "business_type",
      "country",
      "owner_name",
      "email",
    ]);
  });

  it("does not ask a signed-out visitor for details the account brings", () => {
    expect(missingFields({ name: "" }, { signedIn: false })).toEqual([
      "name",
      "business_type",
      "country",
    ]);
  });

  it("validates email format", () => {
    expect(isValidEmail("a@b.co")).toBe(true);
    expect(isValidEmail("nope")).toBe(false);
  });
});
