/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";
import BusinessDeliveryTab from "../BusinessDeliveryTab";
import BusinessReservationsTab from "../BusinessReservationsTab";
import GuestReservationForm from "../GuestReservationForm";
import { guestReservationAPI } from "@/api/reservations";

const mockT = (key: string) => key;
jest.mock("@/i18n/GuestTranslationProvider", () => ({
  useGuestTranslation: () => ({ t: mockT, currentLanguage: "en" }),
}));
jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { error: jest.fn(), success: jest.fn() },
}));
jest.mock("@/api/reservations", () => ({
  guestReservationAPI: { getSettings: jest.fn(), getAvailability: jest.fn() },
}));

const getSettings = guestReservationAPI.getSettings as jest.Mock;
const retryName = "businessPage.error.retry";
const notAvailable = "Reservations Not Available";

it("offers a retry in the reservations tab", () => {
  const onRetry = jest.fn();
  render(
    <BusinessReservationsTab
      customUrl="biz"
      businessName="Biz"
      reservationsEnabled={false}
      reservationPartnerLinks={[]}
      reservationFailed
      onRetry={onRetry}
      designSettings={{}}
      t={mockT}
    />,
  );
  fireEvent.click(screen.getByRole("button", { name: retryName }));
  expect(onRetry).toHaveBeenCalledTimes(1);
});

it("offers a retry in the delivery tab", () => {
  const onRetry = jest.fn();
  render(
    <BusinessDeliveryTab
      businessId={1}
      businessName="Biz"
      customUrl="biz"
      deliveryEnabled={false}
      deliveryPartnerLinks={[]}
      deliveryFailed
      onRetry={onRetry}
      designSettings={{}}
      onQuoteReady={jest.fn()}
      t={mockT}
    />,
  );
  fireEvent.click(screen.getByRole("button", { name: retryName }));
  expect(onRetry).toHaveBeenCalledTimes(1);
});

describe("GuestReservationForm settings", () => {
  beforeEach(() => {
    getSettings.mockReset();
    jest.spyOn(console, "error").mockImplementation(() => {});
  });

  it("does not say the venue takes no bookings when the request failed", async () => {
    getSettings.mockRejectedValueOnce(new Error("Network Error"));
    render(<GuestReservationForm customUrl="biz" businessName="Biz" />);
    const retry = await screen.findByRole("button", { name: retryName });
    expect(screen.queryByText(notAvailable)).toBeNull();

    getSettings.mockResolvedValueOnce({
      enabled: true,
      min_party_size: 1,
      max_party_size: 12,
      max_advance_days: 30,
      external_partner_links: [],
    });
    fireEvent.click(retry);
    expect(await screen.findByText("Reserve Your Table")).toBeInTheDocument();
  });

  it("still says so when booking is off", async () => {
    getSettings.mockResolvedValueOnce({ enabled: false });
    render(<GuestReservationForm customUrl="biz" businessName="Biz" />);
    expect(await screen.findByText(notAvailable)).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: retryName })).toBeNull();
  });
});
