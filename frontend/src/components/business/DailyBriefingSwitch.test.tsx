/** @jest-environment jsdom */
import React from "react";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { DailyBriefingSwitch } from "./DailyBriefingSwitch";

const mockGet = jest.fn();
const mockUpdate = jest.fn();
jest.mock("@/api/business", () => ({
  getBusiness: (...args: unknown[]) => mockGet(...args),
  updateBusiness: (...args: unknown[]) => mockUpdate(...args),
}));
jest.mock("@/contexts/ToastContext", () => {
  const toast = { showSuccess: jest.fn(), showError: jest.fn() };
  return { useToast: () => toast };
});

const show = (accountOff = false) =>
  render(
    <DailyBriefingSwitch businessId={7} accountOff={accountOff} tString={(key) => key} />,
  );
const toggle = () => screen.getByRole("switch", { name: "notifications.venueBriefing" });

beforeEach(() => {
  jest.clearAllMocks();
  mockGet.mockResolvedValue({ daily_briefing_enabled: true });
});

it("turns the briefing off for this restaurant only", async () => {
  mockUpdate.mockResolvedValue({});
  show();
  await waitFor(() => expect(toggle()).toBeEnabled());
  expect(toggle()).toBeChecked();
  await userEvent.click(toggle());
  expect(mockUpdate).toHaveBeenCalledWith(7, { daily_briefing_enabled: false });
  await waitFor(() => expect(toggle()).toBeEnabled());
  expect(toggle()).not.toBeChecked();
});

it("goes back when saving fails", async () => {
  mockUpdate.mockRejectedValue(new Error("down"));
  show();
  await waitFor(() => expect(toggle()).toBeEnabled());
  await userEvent.click(toggle());
  await waitFor(() => expect(toggle()).toBeChecked());
});

it("says that the account switch stops it", async () => {
  show(true);
  expect(await screen.findByText("notifications.venueBriefingAccountOff")).toBeInTheDocument();
  expect(toggle()).toBeDisabled();
  expect(toggle()).not.toBeChecked();
});
