/** @jest-environment jsdom */
/**
 * Wave 4 Task 14: ReservationSettings adopts shared SaveBar + unsaved-changes guard.
 */
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

const mockSetDirty = jest.fn();
jest.mock("@/hooks/unsavedChangesRegistry", () => ({
  setDirty: (...a: unknown[]) => mockSetDirty(...a),
}));

const baseSettings = {
  id: 1,
  business_id: 1,
  enabled: true,
  min_party_size: 1,
  max_party_size: 10,
  max_advance_days: 30,
  default_duration: 90,
  min_advance_minutes: 30,
  slot_interval_minutes: 30,
  service_buffer_minutes: 15,
  max_covers_per_slot: 50,
  auto_assign_tables: false,
  approval_mode: "auto" as const,
  allow_waitlist: true,
  hold_duration_minutes: 15,
  allow_cancellation: true,
  cancellation_deadline: 24,
  no_show_grace_minutes: 15,
  send_confirmation_email: true,
  send_reminder_email: false,
  reminder_hours_before: 2,
  external_partner_links: [],
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
};

jest.mock("@/api/reservations", () => ({
  reservationAPI: {
    getSettings: jest.fn(() => Promise.resolve({ ...baseSettings })),
    updateSettings: jest.fn(),
  },
}));

import { reservationAPI } from "@/api/reservations";
import ReservationSettings from "../ReservationSettings";

it("renders the shared SaveBar and registers the unsaved-changes guard", async () => {
  render(<ReservationSettings businessId={1} />);
  await waitFor(() =>
    expect(
      screen.getByRole("button", { name: /businessSettings\.saveBar\.save/ }),
    ).toBeInTheDocument(),
  );
  expect(mockSetDirty).toHaveBeenCalledWith("reservation-settings", false);
});

it("offers no setting that does nothing", async () => {
  render(<ReservationSettings businessId={1} />);
  await screen.findByLabelText(/noShowGracePeriod/);
  // Stored, but nothing reads it: pending requests expire on their own clock.
  expect(screen.queryByLabelText(/holdDuration/)).not.toBeInTheDocument();
});

it("marks an incomplete partner link instead of sending a save that is refused", async () => {
  (reservationAPI.getSettings as jest.Mock).mockResolvedValueOnce({
    ...baseSettings,
    external_partner_links: [{ name: "Resy", url: "https://resy.com/x" }],
  });
  render(<ReservationSettings businessId={1} />);
  fireEvent.change(
    await screen.findByLabelText(/partnerLinks\.nameLabel/),
    { target: { value: "Resy booking" } },
  );
  fireEvent.click(
    screen.getByRole("button", { name: /businessSettings\.saveBar\.save/ }),
  );

  expect(
    await screen.findByText(/partnerLinks\.iconRequired/),
  ).toBeInTheDocument();
  expect(reservationAPI.updateSettings).not.toHaveBeenCalled();
});

it("names the partner limit instead of sending a save that is refused", async () => {
  (reservationAPI.updateSettings as jest.Mock).mockClear();
  (reservationAPI.getSettings as jest.Mock).mockResolvedValueOnce({
    ...baseSettings,
    external_partner_links: Array.from({ length: 6 }, () => ({
      name: "Resy",
      url: "https://resy.com/x",
      provider_key: "resy",
    })),
  });
  render(<ReservationSettings businessId={1} />);
  fireEvent.change(
    (await screen.findAllByLabelText(/partnerLinks\.nameLabel/))[0],
    { target: { value: "Resy booking" } },
  );
  fireEvent.click(
    screen.getByRole("button", { name: /businessSettings\.saveBar\.save/ }),
  );
  expect(screen.getByRole("alert")).toHaveTextContent(/partnerLinks\.maxReached/);
  expect(reservationAPI.updateSettings).not.toHaveBeenCalled();
});

it("keeps an edit made while the save runs, and leaves it unsaved", async () => {
  let finish!: (v: unknown) => void;
  (reservationAPI.updateSettings as jest.Mock).mockReturnValueOnce(
    new Promise((resolve) => (finish = resolve)),
  );
  (reservationAPI.getSettings as jest.Mock).mockResolvedValueOnce({
    ...baseSettings,
    external_partner_links: [
      { name: "Resy", url: "https://resy.com/x", provider_key: "resy" },
    ],
  });
  render(<ReservationSettings businessId={1} />);
  const name = await screen.findByLabelText(/partnerLinks\.nameLabel/);
  fireEvent.change(name, { target: { value: "Resy one" } });
  fireEvent.click(
    screen.getByRole("button", { name: /businessSettings\.saveBar\.save/ }),
  );
  const sent = (reservationAPI.updateSettings as jest.Mock).mock.lastCall[1];
  fireEvent.change(name, { target: { value: "Resy two" } });
  await act(async () => finish(sent));

  expect(screen.getByLabelText(/partnerLinks\.nameLabel/)).toHaveValue("Resy two");
  expect(mockSetDirty).toHaveBeenLastCalledWith("reservation-settings", true);
});
