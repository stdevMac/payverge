/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import EnableAlertSoundButton from "../EnableAlertSoundButton";

const enableSound = jest.fn(() => Promise.resolve());
const disableDeviceSound = jest.fn();
let mockAlerts: Record<string, unknown> | null;
jest.mock("../useOperationalAlerts", () => ({
  useOptionalOperationalAlerts: () => mockAlerts,
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key.split(".").pop(),
}));

const alerts = (sound: boolean, deviceSoundOn = false, enabled = true) => ({
  settings: { enabled, sound_enabled: sound },
  audioBlocked: false,
  deviceSoundOn,
  enableSound,
  disableDeviceSound,
});

beforeEach(() => jest.clearAllMocks());

it("offers sound for this device when the venue keeps it off", async () => {
  mockAlerts = alerts(false);
  render(<EnableAlertSoundButton />);
  fireEvent.click(screen.getByRole("button", { name: "turnOnDeviceSound" }));
  await waitFor(() => expect(enableSound).toHaveBeenCalledTimes(1));
});

it("lets the person take the choice back", () => {
  mockAlerts = alerts(false, true);
  render(<EnableAlertSoundButton />);
  fireEvent.click(screen.getByRole("button", { name: "turnOffDeviceSound" }));
  expect(disableDeviceSound).toHaveBeenCalledTimes(1);
  expect(enableSound).not.toHaveBeenCalled();
});

it("is not there when the venue turned every alert off", () => {
  mockAlerts = alerts(false, false, false);
  render(<EnableAlertSoundButton />);
  expect(screen.queryByRole("button")).toBeNull();
});
