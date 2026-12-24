/** @jest-environment jsdom */
/**
 * Error-state recovery: a failed cancel must not dead-end. The error card
 * offers Retry (re-runs the action) and a View Reservation link built from
 * the URL confirmation code — no loaded reservation object required.
 */
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import ReservationActionPage from "./page";
import { guestReservationAPI } from "@/api/reservations";

const mockGet = jest.fn();
const mockReplace = jest.fn();
jest.mock("next/navigation", () => ({
  useParams: () => ({ confirmationCode: "ABC123", action: "cancel" }),
  useSearchParams: () => ({ get: mockGet }),
  useRouter: () => ({ replace: mockReplace }),
}));

jest.mock("@/api/reservations", () => ({
  guestReservationAPI: {
    cancelReservation: jest.fn(),
    getReservation: jest.fn(),
  },
}));

describe("ReservationActionPage error recovery", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    localStorage.clear();
    (guestReservationAPI.getReservation as jest.Mock).mockRejectedValue(
      new Error("offline"),
    );
    mockGet.mockImplementation(() => null);
  });

  it("offers retry and a reservation link when the cancel call fails", async () => {
    (guestReservationAPI.cancelReservation as jest.Mock).mockRejectedValueOnce(
      new Error("network down"),
    );

    render(<ReservationActionPage />);
    fireEvent.click(await screen.findByText("Cancel Reservation"));

    // Error state reached; retry CTA present (guest key bill.retry).
    const retry = await screen.findByText("Try Again");

    // View Reservation link works WITHOUT a loaded reservation object.
    // NextUI Button as={Link} renders <a role="button">, so query by text.
    const viewLink = screen.getByText("View Reservation").closest("a");
    expect(viewLink).toHaveAttribute("href", "/reservations/ABC123?lang=en");

    // Retry actually re-runs the action.
    (guestReservationAPI.cancelReservation as jest.Mock).mockRejectedValueOnce(
      new Error("still down"),
    );
    fireEvent.click(retry);
    await waitFor(() => {
      expect(guestReservationAPI.cancelReservation).toHaveBeenCalledTimes(2);
    });
  });

  it("names the restaurant, and offers no cancel once it is cancelled", async () => {
    const details = (status: string) => ({
      reservation: {
        id: 9,
        business_id: 42,
        customer_name: "Ana",
        party_size: 2,
        reservation_time: "2126-06-20T19:00:00.000Z",
        status,
        confirmation_code: "ABC123",
      },
      business_name: "Le Bistro",
      business_custom_url: "le-bistro",
    });
    const read = guestReservationAPI.getReservation as jest.Mock;
    read.mockResolvedValue(details("confirmed"));
    const { unmount } = render(<ReservationActionPage />);
    expect(await screen.findByText("Le Bistro")).toBeInTheDocument();
    expect(screen.getByText("Cancel Reservation")).toBeInTheDocument();
    unmount();

    read.mockResolvedValue(details("cancelled"));
    render(<ReservationActionPage />);
    expect(
      await screen.findByText("This reservation was already cancelled."),
    ).toBeInTheDocument();
    expect(screen.queryByText("Cancel Reservation")).not.toBeInTheDocument();
  });
});
