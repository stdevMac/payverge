/** @jest-environment jsdom */
/** A server without email must not offer or promise reservation emails. */
import React from "react";
import { render, screen } from "@testing-library/react";

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (key: string) => key,
}));
const mockGetSettings = jest.fn();
jest.mock("@/api/reservations", () => ({
  reservationAPI: { getSettings: () => mockGetSettings() },
}));

import { setInstanceForTests } from "@/hooks/useInstance";
import ReservationSettings from "@/components/business/ReservationSettings";
import ReservationToggle from "@/components/business/ReservationToggle";

const NS = "businessDashboard.reservations";
afterEach(() => setInstanceForTests(null));

it.each([true, false])("follows the email feature: %s", async (email) => {
  setInstanceForTests({ features: { email } } as never);
  mockGetSettings.mockResolvedValue({
    enabled: true,
    min_party_size: 1,
    max_party_size: 10,
    max_advance_days: 30,
    default_duration: 90,
    min_advance_minutes: 30,
    slot_interval_minutes: 15,
    service_buffer_minutes: 0,
    max_covers_per_slot: 0,
    approval_mode: "auto",
    hold_duration_minutes: 15,
    cancellation_deadline: 2,
    no_show_grace_minutes: 15,
    send_confirmation_email: true,
    send_reminder_email: true,
    reminder_hours_before: 2,
    external_partner_links: [],
  });
  const settings = render(<ReservationSettings businessId={7} />);
  await screen.findByText(`${NS}.settings.notifications`);
  expect(screen.queryByText(`${NS}.settings.emailOff`) === null).toBe(email);
  expect(screen.queryByText(`${NS}.settings.sendReminderEmail`) !== null).toBe(email);
  settings.unmount();

  mockGetSettings.mockResolvedValue({ enabled: false });
  render(<ReservationToggle businessId={7} isLocked={false} />);
  await screen.findByText(`${NS}.toggle.features.booking`);
  expect(screen.queryByText(`${NS}.toggle.features.notifications`) !== null).toBe(email);
});
