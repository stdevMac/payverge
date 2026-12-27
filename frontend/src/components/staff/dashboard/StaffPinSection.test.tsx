/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import StaffPinSection from "./StaffPinSection";
import { getOwnPinStatus } from "@/api/staff";

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));
jest.mock("@/api/staff", () => ({ getOwnPinStatus: jest.fn() }));
jest.mock("../StaffPinModal", () => ({
  __esModule: true,
  default: (props: { isOpen: boolean; requireCurrentPin: boolean }) =>
    props.isOpen ? (
      <div data-testid="pin-modal">{String(props.requireCurrentPin)}</div>
    ) : null,
}));

const mockStatus = getOwnPinStatus as jest.Mock;
const renderSection = () =>
  render(
    <QueryClientProvider
      client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}
    >
      <StaffPinSection businessId="42" staffId={7} />
    </QueryClientProvider>,
  );

it.each([
  [false, /profileSet/],
  [true, /profileChange/],
])("with has_pin %s offers the matching action", async (hasPin, name) => {
  mockStatus.mockResolvedValue({ hasPin, missing: false });
  renderSection();
  await waitFor(() =>
    expect(screen.getByRole("button", { name })).toBeEnabled(),
  );
  fireEvent.click(screen.getByRole("button", { name }));
  expect(screen.getByTestId("pin-modal")).toHaveTextContent(String(hasPin));
});

it("offers a retry when the PIN status cannot be read", async () => {
  mockStatus.mockRejectedValueOnce(new Error("offline"));
  mockStatus.mockResolvedValue({ hasPin: true, missing: false });
  renderSection();
  fireEvent.click(
    await screen.findByRole("button", { name: /loadError\.retry/ }),
  );
  expect(
    await screen.findByRole("button", { name: /profileChange/ }),
  ).toBeInTheDocument();
});

it("says that a manager without a PIN needs one", async () => {
  mockStatus.mockResolvedValue({ hasPin: false, missing: true });
  renderSection();
  expect(await screen.findByText(/set\.missing/)).toBeInTheDocument();
});
