/** @jest-environment jsdom */
/** A search for a person opens Team; the address can arrive after the screen. */
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { getTestUrl, resetTestUrl } from "@/test/nextNavigationMock";
import StaffManagement from "./StaffManagement";

jest.mock("next/navigation", () =>
  require("@/test/nextNavigationMock").createStatefulNavigationMock(),
);
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (key: string) => key,
}));
jest.mock("../../api/staff", () => ({
  getBusinessStaff: jest.fn().mockResolvedValue({
    staff: ["Dana", "Luis"].map((name, i) => ({
      id: i + 1,
      name,
      email: `${name}@x.com`,
      role: "server",
      business_id: 42,
      is_active: true,
      created_at: "2026-07-01T00:00:00Z",
      updated_at: "",
    })),
    pending_invitations: [],
  }),
}));
jest.mock("@/api/positions", () => ({
  positionsApi: { list: jest.fn().mockResolvedValue([]) },
}));
jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => ({ hasAccess: true, loading: false }),
}));
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ isStaffUser: false }),
}));
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => ({ permissions: [], rolePermissions: [] }),
}));
jest.mock("./schedule/LiveFloorBoard", () => ({
  __esModule: true,
  default: () => null,
}));

const HERE = "/business/42/dashboard";

it("takes the person from the address when it arrives, and leaves other addresses alone", async () => {
  resetTestUrl(`${HERE}?tab=analytics&period=week`);
  render(
    <QueryClientProvider client={new QueryClient()}>
      <StaffManagement businessId="42" />
    </QueryClientProvider>,
  );
  expect((await screen.findAllByText("Luis")).length).toBeGreaterThan(0);
  expect(getTestUrl()).toBe(`${HERE}?tab=analytics&period=week`);

  act(() => resetTestUrl(`${HERE}?tab=staff&staffSearch=Dana`));
  const field = await screen.findByDisplayValue("Dana");
  expect(screen.queryByText("Luis")).not.toBeInTheDocument();

  fireEvent.change(field, { target: { value: "Lu" } });
  await waitFor(() => expect(getTestUrl()).toContain("staffSearch=Lu"));
  expect(field).toHaveValue("Lu");
});
