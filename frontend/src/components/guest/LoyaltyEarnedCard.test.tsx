/** @jest-environment jsdom */
import React from "react";
import { render, screen, waitFor } from "@testing-library/react";
import LoyaltyEarnedCard from "./LoyaltyEarnedCard";
import { getPointsEarned } from "@/api/loyalty";

jest.mock("@/api/loyalty", () => ({ getPointsEarned: jest.fn() }));
let mockSignedIn = true;
jest.mock("@/contexts/CustomerAuthContext", () => ({
  useCustomerAuth: () => ({ isAuthenticated: mockSignedIn }),
}));
jest.mock("@/i18n/GuestTranslationProvider", () => ({
  useGuestTranslation: () => ({
    t: (key: string, vars?: Record<string, string | number>) =>
      vars ? `${key}:${JSON.stringify(vars)}` : key,
    currentLanguage: "en",
  }),
}));

describe("LoyaltyEarnedCard", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockSignedIn = true;
  });

  it("renders points earned for a signed-in member", async () => {
    (getPointsEarned as jest.Mock).mockResolvedValue({
      points_earned: 40,
      total_points: 240,
    });
    render(<LoyaltyEarnedCard tableCode="TBL-1" billNumber="B-100" crmEnabled />);
    expect(await screen.findByTestId("loyalty-earned-card")).toBeInTheDocument();
    expect(screen.getByText('bill.pointsEarned:{"points":40}')).toBeInTheDocument();
  });

  it("asks nothing for a guest who is not signed in, or without the program", () => {
    const { rerender } = render(
      <LoyaltyEarnedCard tableCode="TBL-1" billNumber="B-100" crmEnabled={false} />,
    );
    mockSignedIn = false;
    rerender(<LoyaltyEarnedCard tableCode="TBL-1" billNumber="B-100" crmEnabled />);
    expect(getPointsEarned).not.toHaveBeenCalled();
  });

  it("renders nothing when the session has ended (401)", async () => {
    (getPointsEarned as jest.Mock).mockRejectedValue({
      response: { status: 401, data: { code: "AUTH_TOKEN_MISSING" } },
    });
    render(<LoyaltyEarnedCard tableCode="TBL-1" billNumber="B-100" crmEnabled />);
    await waitFor(() => expect(getPointsEarned).toHaveBeenCalled());
    expect(screen.queryByTestId("loyalty-earned-card")).not.toBeInTheDocument();
  });
});
