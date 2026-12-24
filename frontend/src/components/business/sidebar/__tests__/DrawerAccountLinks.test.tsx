/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import DrawerAccountLinks from "../DrawerAccountLinks";
import { clearStaffSession, redirectToStaffLogin } from "@/utils/staffAuth";

let mockIsStaffUser = false;
const mockLogout = jest.fn(() => Promise.resolve());
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ isStaffUser: mockIsStaffUser }),
}));
jest.mock("@/hooks", () => ({ useLogout: () => ({ logout: mockLogout }) }));
jest.mock("@/utils/staffAuth", () => ({
  clearStaffSession: jest.fn(() => Promise.resolve()),
  redirectToStaffLogin: jest.fn(),
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

beforeEach(() => jest.clearAllMocks());

it("signs an owner out through the shared logout", () => {
  mockIsStaffUser = false;
  render(<DrawerAccountLinks />);
  expect(
    screen.getByRole("link", { name: "navigation.account" }),
  ).toHaveAttribute("href", "/account");
  expect(
    screen.getByRole("link", { name: "navigation.venues" }),
    // Plain /dashboard sends an owner with one venue straight back here.
  ).toHaveAttribute("href", "/dashboard?venues=all");
  fireEvent.click(screen.getByRole("button", { name: "navigation.logout" }));
  expect(mockLogout).toHaveBeenCalledTimes(1);
  expect(clearStaffSession).not.toHaveBeenCalled();
});

it("ends a staff session and returns to the staff sign-in", async () => {
  mockIsStaffUser = true;
  render(<DrawerAccountLinks />);
  fireEvent.click(screen.getByRole("button", { name: "navigation.logout" }));
  await waitFor(() => expect(redirectToStaffLogin).toHaveBeenCalled());
  expect(clearStaffSession).toHaveBeenCalledTimes(1);
  expect(mockLogout).not.toHaveBeenCalled();
});
