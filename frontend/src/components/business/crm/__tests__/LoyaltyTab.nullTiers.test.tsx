/** @jest-environment jsdom */
import React from "react";
import { render, screen } from "@testing-library/react";
import LoyaltyTab from "../LoyaltyTab";

jest.mock("@/api/loyalty", () => ({
  getLoyalty: () =>
    Promise.resolve({
      program: {
        id: 0,
        business_id: 1,
        enabled: false,
        points_per_dollar: 1,
        redemption_points_per_dollar: 100,
      },
      tiers: null,
    }),
  putLoyalty: jest.fn(),
  previewLoyalty: jest.fn(),
}));
jest.mock("@/api/business", () => ({
  getBusiness: jest.fn(() =>
    Promise.resolve({ id: 1, default_currency: "USD" }),
  ),
}));
jest.mock("@/contexts/ToastContext", () => ({
  useToast: () => ({
    showSuccess: jest.fn(),
    showError: jest.fn(),
    showInfo: jest.fn(),
    showWarning: jest.fn(),
  }),
}));

// A venue without a loyalty program: the backend used to send `tiers: null`.
it("opens the editor for a venue that has no tiers yet", async () => {
  render(<LoyaltyTab businessId={1} />);
  expect(await screen.findByTestId("loyalty-points-rate")).toBeInTheDocument();
  expect(screen.queryByRole("alert")).toBeNull();
});
