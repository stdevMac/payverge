/** @jest-environment jsdom */
// The on/off control saves by itself: it must not leave the page with "unsaved
// changes", and must not hide edits the operator really has pending.
import React from "react";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { asDollars } from "@/types/money";

let toggle: (enabled: boolean) => void;
const mockToast = { showError: jest.fn(), showSuccess: jest.fn() };
const mockAccess = { hasAccess: true, loading: false };
const mockGet = jest.fn();
const mockUpdate = jest.fn();
const mockStatus = jest.fn();

jest.mock("@/contexts/ToastContext", () => ({ useToast: () => mockToast }));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));
jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => mockAccess,
}));
jest.mock("@/hooks/useUnsavedChangesGuard", () => ({
  useUnsavedChangesGuard: (dirty: boolean) => {
    (globalThis as any).__dirty = dirty;
  },
}));
jest.mock("@/api/delivery", () => ({
  deliveryApi: {
    getDeliverySettings: () => mockGet(),
    updateDeliverySettings: (...args: unknown[]) => mockUpdate(...args),
    getBusinessDeliveries: jest.fn().mockResolvedValue({ deliveries: [] }),
  },
}));
jest.mock("../delivery/useDeliveryQueries", () => ({
  useDeliveryBusiness: () => ({ data: null }),
}));
jest.mock("../DeliveryToggle", () => ({
  DeliveryToggle: (props: { onStatusChange: (enabled: boolean) => void }) => {
    toggle = props.onStatusChange;
    return <div data-testid="toggle" />;
  },
}));
jest.mock("../delivery/ConfigurationSection", () => ({
  ConfigurationSection: (props: any) => (
    <>
      <output data-testid="in-house">
        {String(props.settings.in_house_delivery_enabled)}
      </output>
      <button onClick={() => props.onChange("estimated_prep_time", 40)}>
        edit
      </button>
    </>
  ),
}));
jest.mock("../delivery/ZonesSection", () => ({
  ZonesSection: () => null,
  ensureZoneClientKeys: (zones: unknown[]) => zones,
  reconcileZoneClientKeys: (_prev: unknown, next: unknown[]) => next,
}));
jest.mock("../delivery/HoursSection", () => ({ HoursSection: () => null }));
jest.mock("../delivery/PartnersSection", () => ({
  PartnersSection: () => null,
}));
jest.mock("../delivery/CustomerNoteSection", () => ({
  CustomerNoteSection: () => null,
}));

import DeliverySettings from "../DeliverySettings";

const dirty = () => (globalThis as any).__dirty as boolean;

beforeEach(async () => {
  mockGet.mockResolvedValue({
    business_id: 1,
    delivery_enabled: true,
    in_house_delivery_enabled: true,
    third_party_enabled: false,
    payment_mode: "cash_on_delivery",
    flat_delivery_fee: asDollars(4),
    estimated_prep_time: 15,
    external_partner_links: [],
    zones: [{ id: 1, name: "A", is_active: true }],
  });
  render(<DeliverySettings businessId={1} onDeliveryStatusChange={mockStatus} />);
  await screen.findByTestId("toggle");
});

it("is clean after switching delivery off and on without edits", () => {
  act(() => toggle(false));
  expect(dirty()).toBe(false);
  act(() => toggle(true));
  expect(dirty()).toBe(false);
  // As the toggle saved it: there is an active zone.
  expect(screen.getByTestId("in-house")).toHaveTextContent("true");
});

it("keeps a pending edit unsaved across the switch", () => {
  fireEvent.click(screen.getByText("edit"));
  act(() => toggle(false));
  act(() => toggle(true));
  expect(dirty()).toBe(true);
});

it("asks for a zone to be turned on when every zone is off", async () => {
  const settings = await mockGet();
  mockGet.mockResolvedValue({
    ...settings,
    zones: [{ id: 1, name: "A", is_active: false }],
  });
  render(<DeliverySettings businessId={1} />);
  expect(await screen.findByText(/turnOnZoneHint$/)).toBeInTheDocument();
  expect(screen.queryByText(/addProviderHint$/)).not.toBeInTheDocument();
});

it("saves only the edit, and shows that delivery was switched off elsewhere", async () => {
  mockUpdate.mockReset();
  mockUpdate.mockResolvedValue({
    ...(await mockGet()),
    delivery_enabled: false,
    in_house_delivery_enabled: false,
    estimated_prep_time: 40,
  });
  fireEvent.click(screen.getByText("edit"));
  await act(async () => {
    fireEvent.click(screen.getByRole("button", { name: /save\.button$/ }));
  });
  expect(mockUpdate).toHaveBeenCalledTimes(1);
  expect(mockUpdate).toHaveBeenCalledWith(1, { estimated_prep_time: 40 });
  expect(mockStatus).toHaveBeenLastCalledWith(false);
  expect(screen.queryByTestId("in-house")).not.toBeInTheDocument();
  expect(dirty()).toBe(false);
});
