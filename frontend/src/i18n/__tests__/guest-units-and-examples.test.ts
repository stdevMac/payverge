import fs from "fs";
import path from "path";

const DIR = path.resolve(__dirname, "../guest-messages");
const messages = (locale: string) =>
  JSON.parse(fs.readFileSync(path.join(DIR, `${locale}.json`), "utf8"));

// Languages that do not write minutes as the Latin "min".
it.each(["ar", "hi", "ja", "ko", "ru", "th", "tr", "vi", "zh"])(
  "%s writes delivery minutes in its own words",
  (locale) => {
    const value = messages(locale).businessPage.guestDelivery.minutesValue;
    expect(value).toContain("{minutes}");
    expect(value).not.toMatch(/\bmin\b/);
  },
);

const others = fs
  .readdirSync(DIR)
  .filter((file) => /^[a-z]{2}(-[A-Z]{2})?\.json$/.test(file))
  .map((file) => file.replace(".json", ""))
  .filter((locale) => locale !== "en");

it.each(others)("%s has its own word for an example tax number", (locale) => {
  const value = messages(locale).menu.fiscalCustomer.docNumberPlaceholder;
  expect(value).toContain("20-12345678-3");
  expect(value).not.toContain("e.g.");
});

it("covers all guest languages", () => {
  expect(others).toHaveLength(20);
});
