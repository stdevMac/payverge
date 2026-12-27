/**
 * A money field whose text cannot be read keeps the old amount in the form, so
 * Save has to stop instead of reporting success for the old amount.
 *
 * @jest-environment jsdom
 */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { asDollars } from "@/types/money";

const mockShowError = jest.fn();
const mockShowSuccess = jest.fn();
const mockGetDeliverySettings = jest.fn();
const mockUpdateDeliverySettings = jest.fn();

const mockToast = {
  showError: mockShowError,
  showSuccess: mockShowSuccess,
  showInfo: jest.fn(),
  showWarning: jest.fn(),
};
const mockTier = {
  hasAccess: true,
  loading: false,
  isSuspended: false,
  access: null,
  error: null,
  refetch: jest.fn(),
};
let mockRealDirtyForm = false;
const mockDirtyForm = {
  dirty: true,
  markClean: jest.fn(),
  markDirty: jest.fn(),
  reset: jest.fn(),
};
const mockDeliveryBusiness = { data: null, isLoading: false };

jest.mock("@/lib/sentry/reporting", () => ({
  captureClientError: jest.fn(),
}));

jest.mock("@/contexts/ToastContext", () => ({
  useToast: () => mockToast,
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "es", setLocale: jest.fn() }),
  getTranslation: (key: string) => key,
}));

jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => mockTier,
}));

jest.mock("@/hooks/useDirtyForm", () => {
  const actual = jest.requireActual("@/hooks/useDirtyForm");
  return {
    ...actual,
    useDirtyForm: (...args: unknown[]) => {
      const real = actual.useDirtyForm(...args);
      return mockRealDirtyForm ? real : mockDirtyForm;
    },
  };
});

jest.mock("@/hooks/useUnsavedChangesGuard", () => ({
  useUnsavedChangesGuard: () => {},
}));

jest.mock("@/api/delivery", () => ({
  deliveryApi: {
    getDeliverySettings: (...args: unknown[]) =>
      mockGetDeliverySettings(...args),
    updateDeliverySettings: (...args: unknown[]) =>
      mockUpdateDeliverySettings(...args),
    getDeliveryOrders: jest.fn().mockResolvedValue([]),
    getBusinessDeliveries: jest.fn().mockResolvedValue({ deliveries: [] }),
  },
}));

jest.mock("../delivery/useDeliveryQueries", () => ({
  useDeliveryBusiness: () => mockDeliveryBusiness,
}));

jest.mock("../delivery/HoursSection", () => ({ HoursSection: () => null }));
jest.mock("../delivery/PartnersSection", () => ({
  PartnersSection: () => null,
}));
jest.mock("../delivery/CustomerNoteSection", () => ({
  CustomerNoteSection: () => null,
}));

import DeliverySettings from "../DeliverySettings";

const settings = {
  business_id: 1,
  delivery_enabled: true,
  in_house_delivery_enabled: true,
  third_party_enabled: false,
  payment_mode: "cash_on_delivery" as const,
  online_payment_available: false,
  flat_delivery_fee: asDollars(3.99),
  free_delivery_minimum: asDollars(25),
  minimum_order_amount: asDollars(10),
  estimated_prep_time: 15,
  max_concurrent_deliveries: 5,
  delivery_hours_same_as_business: true,
  delivery_instructions: "",
  external_partner_links: [],
  zones: [
    {
      id: 1,
      name: "Zone A",
      delivery_fee: asDollars(4),
      minimum_order_amount: asDollars(15),
      estimated_time: 30,
      priority: 1,
      cutoff_buffer_minutes: 0,
      is_active: true,
      boundaries: {},
    },
  ],
  partner_fallback_available: false,
  estimated_delivery_minutes: 0,
};

const SAVE_BLOCKED = "deliverySettings.focused.configuration.invalidMoney";
const save = () =>
  fireEvent.click(screen.getAllByRole("button", { name: /save/i })[0]);

beforeEach(() => {
  jest.clearAllMocks();
  mockRealDirtyForm = false;
  mockGetDeliverySettings.mockResolvedValue(settings);
  mockUpdateDeliverySettings.mockResolvedValue(settings);
});

it("saves typed postal codes with one press, without leaving the field first", async () => {
  mockRealDirtyForm = true;
  render(<DeliverySettings businessId={1} />);
  fireEvent.click(await screen.findByRole("button", { expanded: false }));
  const input = await screen.findByTestId("zone-postal-codes");
  fireEvent.change(input, { target: { value: "1425, 1414" } });
  expect(input).toHaveValue("1425, 1414");
  save();
  await waitFor(() => expect(mockUpdateDeliverySettings).toHaveBeenCalled());
  expect(mockUpdateDeliverySettings.mock.calls[0][1].zones).toEqual([
    expect.objectContaining({
      boundaries: expect.objectContaining({ postal_codes: ["1425", "1414"] }),
    }),
  ]);
});

it("refuses to save an ambiguous delivery fee", async () => {
  render(<DeliverySettings businessId={1} />);
  const input = await screen.findByDisplayValue("3,99");
  fireEvent.change(input, { target: { value: "1.500" } });
  fireEvent.blur(input);
  expect(input).toHaveValue("1.500");
  save();
  expect(mockShowError).toHaveBeenCalledWith(SAVE_BLOCKED);
  expect(mockUpdateDeliverySettings).not.toHaveBeenCalled();

  fireEvent.change(input, { target: { value: "1500" } });
  fireEvent.blur(input);
  save();
  await waitFor(() => expect(mockUpdateDeliverySettings).toHaveBeenCalled());
  expect(mockUpdateDeliverySettings.mock.calls[0][1]).toMatchObject({
    flat_delivery_fee: 1500,
  });
});
