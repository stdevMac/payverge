/** @jest-environment jsdom */
/**
 * L3-21: AI onboarding opens straight into the tools — there is no plan gate.
 */
import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";

const mockReview = jest.fn();

jest.mock("../PDFDigitizer", () => ({
  __esModule: true,
  default: ({ onExtracted }: { onExtracted: (menu: unknown) => void }) => (
    <button
      data-testid="pdf-digitizer"
      onClick={() => onExtracted({ restaurant_name: "Scanned", currency: "$", categories: [] })}
    >
      PDF
    </button>
  ),
}));
jest.mock("../AIWizard", () => ({
  __esModule: true,
  default: ({ onMenuGenerated }: { onMenuGenerated: (menu: unknown) => void }) => (
    <button
      data-testid="ai-wizard"
      onClick={() =>
        onMenuGenerated({
          categories: [
            {
              name: "Mains",
              items: [
                {
                  name: "Soup",
                  description: "",
                  price: 10,
                  options: [{ name: "Half portion", price_change: -3 }],
                },
              ],
            },
          ],
        })
      }
    >
      Wizard
    </button>
  ),
}));
jest.mock("../MenuReviewEditor", () => ({
  __esModule: true,
  default: (props: { extractedMenu: ExtractedMenu; currency: string }) => {
    mockReview(props);
    return <p>review of {props.extractedMenu.restaurant_name}</p>;
  },
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

import AIMenuOnboarding from "../index";
import type { ExtractedMenu } from "@/api/business";
import { mapExtractedMenu } from "../MenuReviewEditor.transform";

beforeEach(() => mockReview.mockClear());

describe("L3-21 AI onboarding entry", () => {
  it("lets a scan that ends in the background wait for the tool in use", () => {
    render(
      <AIMenuOnboarding businessId={1} currency="USD" onImportComplete={jest.fn()} />,
    );
    const scan = screen.getByTestId("pdf-digitizer");
    fireEvent.click(screen.getByRole("button", { name: /tabs\.pasteList/ }));
    const list = screen.getByRole("textbox");
    fireEvent.change(list, { target: { value: "Soup 8" } });
    fireEvent.click(scan);

    expect(mockReview).not.toHaveBeenCalled();
    expect(list).toHaveValue("Soup 8");
    expect(list).toBeVisible();

    fireEvent.click(
      screen.getByRole("button", { name: "aiMenuOnboarding.pdfDigitizer.success.title" }),
    );
    expect(screen.getByText("review of Scanned")).toBeInTheDocument();
    expect(screen.queryByRole("textbox")).toBeNull();
  });

  it("opens on the PDF tab with no upsell", () => {
    render(
      <AIMenuOnboarding businessId={1} currency="USD" onImportComplete={jest.fn()} />,
    );
    expect(screen.getByTestId("pdf-digitizer")).toBeInTheDocument();
    expect(screen.queryByTestId("ai-upsell-pdf")).not.toBeInTheDocument();
    expect(screen.queryByTestId("ai-upsell-wizard")).not.toBeInTheDocument();
  });

  it("keeps the sign of a wizard option that lowers the price", () => {
    render(
      <AIMenuOnboarding
        businessId={1}
        currency="USD"
        initialTab="wizard"
        onImportComplete={jest.fn()}
      />,
    );
    fireEvent.click(screen.getByTestId("ai-wizard"));
    const { extractedMenu, currency } = mockReview.mock.calls[0][0];
    const [category] = mapExtractedMenu(extractedMenu, currency);
    expect(category.items[0].options?.[0].price_change).toBe(-3);
  });
});
