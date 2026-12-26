/** @jest-environment jsdom */
/**
 * Wave 4 Task 14: ReservationSettings adopts shared SaveBar + unsaved-changes guard.
 */
import React from "react";
import userEvent from "@testing-library/user-event";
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
  await act(async () => finish({ ...baseSettings, ...sent }));

  expect(screen.getByLabelText(/partnerLinks\.nameLabel/)).toHaveValue("Resy two");
  expect(mockSetDirty).toHaveBeenLastCalledWith("reservation-settings", true);
});

it("sends only the edited setting, so a stale window cannot switch reservations on", async () => {
  const update = reservationAPI.updateSettings as jest.Mock;
  update.mockReset();
  // Switched off, and the party size changed, in another window meanwhile.
  const elsewhere = { ...baseSettings, enabled: false, max_party_size: 6 };
  render(<ReservationSettings businessId={1} />);
  const deadline = await screen.findByLabelText(/cancellationDeadline/);
  const save = () =>
    fireEvent.click(
      screen.getByRole("button", { name: /businessSettings\.saveBar\.save/ }),
    );

  // A failed save may have been stored, so its field goes along the next time
  // even though it was put back.
  jest.spyOn(console, "error").mockImplementationOnce(() => {});
  update.mockRejectedValueOnce(new Error("timeout"));
  fireEvent.change(deadline, { target: { value: "0" } });
  save();
  await waitFor(() => expect(update).toHaveBeenCalledTimes(1));
  expect(update).toHaveBeenLastCalledWith(1, { cancellation_deadline: 0 });
  await waitFor(() => expect(mockSetDirty).toHaveBeenLastCalledWith("reservation-settings", true));

  fireEvent.change(deadline, { target: { value: "24" } });
  fireEvent.click(screen.getByRole("switch", { name: /allowWaitlist/ }));
  update.mockResolvedValueOnce({ ...elsewhere, allow_waitlist: false });
  await act(async () => save());
  expect(update).toHaveBeenLastCalledWith(1, {
    cancellation_deadline: 24,
    allow_waitlist: false,
  });
  expect(screen.getByLabelText(/maxPartySize/)).toHaveValue("6");

  // The next save starts from what the server stored.
  fireEvent.change(deadline, { target: { value: "12" } });
  update.mockResolvedValueOnce({ ...elsewhere, cancellation_deadline: 12 });
  await act(async () => save());
  expect(update).toHaveBeenLastCalledWith(1, { cancellation_deadline: 12 });
});

it.each([
  ["1.440", 1440],
  ["1,440", 1440],
  ["90", 90],
])("saves %s typed key by key as %d minutes", async (typed, minutes) => {
  const user = userEvent.setup();
  const updateSettings = reservationAPI.updateSettings as jest.Mock;
  updateSettings.mockClear();
  updateSettings.mockImplementation((_id: number, next: object) =>
    Promise.resolve({ ...baseSettings, ...next }),
  );
  render(<ReservationSettings businessId={1} />);
  const field = await screen.findByLabelText(/minAdvanceNotice/);
  await user.clear(field);
  await user.type(field, typed);
  expect(field).toHaveValue(typed);
  await user.tab();
  expect(field).toHaveValue(String(minutes));
  await user.click(
    screen.getByRole("button", { name: /businessSettings\.saveBar\.save/ }),
  );
  await waitFor(() => expect(updateSettings).toHaveBeenCalled());
  expect(updateSettings.mock.calls[0][1]).toMatchObject({
    min_advance_minutes: minutes,
  });
});

it("puts the number back when a field is left empty", async () => {
  const user = userEvent.setup();
  render(<ReservationSettings businessId={1} />);
  const field = await screen.findByLabelText(/defaultDuration/);
  await user.clear(field);
  expect(field).toHaveValue("");
  await user.tab();
  expect(field).toHaveValue("90");
});
