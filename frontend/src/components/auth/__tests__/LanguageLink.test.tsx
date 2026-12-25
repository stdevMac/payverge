/** @jest-environment jsdom */
import { fireEvent, render, screen } from "@testing-library/react";

let mockLocale = "en";
const mockSetLocale = jest.fn();
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: mockLocale, setLocale: mockSetLocale }),
}));

import { LanguageLink } from "../LanguageLink";

const browser = (languages: string[]) =>
  jest.spyOn(window.navigator, "languages", "get").mockReturnValue(languages);

beforeEach(() => mockSetLocale.mockClear());
afterEach(() => jest.restoreAllMocks());

it.each([
  [["en-US"], "es"],
  [["es-MX", "es"], "es"],
  [["es-AR", "es"], "es-AR"],
])("offers Spanish on an English page (browser %j gives %s)", (languages, to) => {
  mockLocale = "en";
  browser(languages);
  render(<LanguageLink />);
  expect(mockSetLocale).not.toHaveBeenCalled();
  const link = screen.getByRole("button", { name: "Español" });
  expect(link).toHaveAttribute("lang", "es");
  fireEvent.click(link);
  expect(mockSetLocale).toHaveBeenCalledWith(to);
});

it.each(["es", "es-AR"])("offers English on a %s page", (current) => {
  mockLocale = current;
  render(<LanguageLink />);
  fireEvent.click(screen.getByRole("button", { name: "English" }));
  expect(mockSetLocale).toHaveBeenCalledWith("en");
});
