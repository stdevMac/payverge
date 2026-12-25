/** @jest-environment jsdom */
import React from "react";
import { render, screen, fireEvent, waitFor } from "@testing-library/react";
import DeliveryAdmin from "../DeliveryAdmin";
import { resetTestUrl } from "@/test/nextNavigationMock";

// L3-43: the sub-tab lives in `?sub=` via useUrlState, so the static
// next/navigation mock in jest.setup.js can never advance the view. Swap in the
// stateful double that actually round-trips router writes back into
// useSearchParams.
jest.mock("@/providers/HybridAuthProvider", () => ({
  useAuth: () => ({ isStaffUser: mockIsStaffUser }),
}));
let mockIsStaffUser = false;
let mockPermissions: string[] = [];
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => ({ permissions: mockPermissions }),
}));
jest.mock("next/navigation", () =>
  require("@/test/nextNavigationMock").createStatefulNavigationMock(),
);

// Mock DeliverySettings to avoid deep render
jest.mock("@/components/business/DeliverySettings", () => ({
  __esModule: true,
  default: ({
    canEdit,
    openingHoursMissing,
    openingHoursHref,
  }: {
    canEdit?: boolean;
    openingHoursMissing?: boolean;
    openingHoursHref?: string;
  }) => (
    <div
      data-testid="delivery-settings"
      data-can-edit={String(canEdit)}
      data-hours-missing={String(openingHoursMissing)}
      data-hours-href={openingHoursHref ?? ""}
    >
      DeliverySettings
    </div>
  ),
}));

const mockGetHours = jest.fn(() => Promise.resolve([]));
jest.mock("@/api/business", () => ({
  ...jest.requireActual("@/api/business"),
  getBusinessOperatingHours: () => mockGetHours(),
}));

// Mock DispatchConsole
jest.mock("../DispatchConsole", () => ({
  __esModule: true,
  default: ({
    canEdit,
    canLoadDrivers,
  }: {
    canEdit?: boolean;
    canLoadDrivers?: boolean;
  }) => (
    <div
      data-testid="dispatch-console"
      data-can-edit={String(canEdit)}
      data-can-load-drivers={String(canLoadDrivers)}
    >
      DispatchConsole
    </div>
  ),
}));

// Mock DriversManager
jest.mock("../DriversManager", () => ({
  __esModule: true,
  default: () => <div data-testid="drivers-manager">DriversManager</div>,
}));

jest.mock("../DeliveryHistory", () => ({
  __esModule: true,
  default: () => <div data-testid="delivery-history">DeliveryHistory</div>,
}));

// Mock translation
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

jest.mock("@/components/business/premium", () => {
  const actual = jest.requireActual("@/components/business/premium");
  return {
    ...actual,
    DashboardTabTransition: ({ children }: { children: React.ReactNode }) => (
      <>{children}</>
    ),
  };
});

// Mock tier hook — grant access by default
jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => ({ hasAccess: true, loading: false }),
}));

// Mock locked view and spinner
jest.mock("@/components/business/DashboardLockedTabView", () => ({
  __esModule: true,
  default: () => <div data-testid="locked-view">Locked</div>,
}));

jest.mock("@/components/ui/spinners/PrimarySpinner", () => ({
  PrimarySpinner: () => <div data-testid="spinner">Loading</div>,
}));

describe("DeliveryAdmin", () => {
  beforeEach(() => {
    mockIsStaffUser = false;
    mockPermissions = [];
    resetTestUrl("/business/1/dashboard?tab=delivery");
  });

  const tabNames = () =>
    screen.getAllByRole("tab").map((tab) => tab.textContent ?? "");

  it("opens on Dispatch and hides driver management for service staff", async () => {
    mockIsStaffUser = true;
    mockPermissions = [
      "delivery:settings:read",
      "delivery:dispatch:read",
      "delivery:dispatch:write",
    ];
    render(<DeliveryAdmin businessId={1} />);

    expect(screen.getByTestId("dispatch-console")).toBeInTheDocument();
    expect(tabNames().join()).not.toMatch(/tabs\.(drivers|performance)/);

    fireEvent.click(
      screen.getByRole("tab", {
        name: /deliverySettings\.dispatch\.tabs\.configuration/,
      }),
    );
    expect(await screen.findByTestId("delivery-settings")).toHaveAttribute(
      "data-can-edit",
      "false",
    );
  });

  it("ignores a link to a sub-tab the role cannot read", () => {
    mockIsStaffUser = true;
    mockPermissions = ["delivery:dispatch:read"];
    resetTestUrl("/business/1/dashboard?tab=delivery&sub=drivers");
    render(<DeliveryAdmin businessId={1} />);

    expect(screen.getByTestId("dispatch-console")).toBeInTheDocument();
    expect(screen.queryByTestId("drivers-manager")).toBeNull();
    expect(tabNames()).toHaveLength(2);
  });

  it.each([
    [["delivery:dispatch:read"], "false", "false"],
    [["delivery:dispatch:read", "delivery:drivers:read"], "false", "true"],
    [["delivery:dispatch:read", "delivery:dispatch:write"], "true", "true"],
  ])("gives the board the rights of %j", (permissions, canEdit, canLoad) => {
    mockIsStaffUser = true;
    mockPermissions = permissions;
    resetTestUrl("/business/1/dashboard?tab=delivery&sub=dispatch");
    render(<DeliveryAdmin businessId={1} />);

    const board = screen.getByTestId("dispatch-console");
    expect(board).toHaveAttribute("data-can-edit", canEdit);
    expect(board).toHaveAttribute("data-can-load-drivers", canLoad);
  });

  it.each([
    [[], 0, "false", false],
    [["settings:read"], 1, "true", false],
    [["settings:read", "settings:write"], 1, "true", true],
  ])("reads and links the opening hours with %j", async (extra, reads, missing, link) => {
    mockIsStaffUser = true;
    mockPermissions = ["delivery:settings:read", ...extra];
    mockGetHours.mockClear();
    render(<DeliveryAdmin businessId={1} />);
    const settings = screen.getByTestId("delivery-settings");
    await waitFor(() =>
      expect(settings).toHaveAttribute("data-hours-missing", missing),
    );
    expect(mockGetHours).toHaveBeenCalledTimes(reads);
    expect(settings.getAttribute("data-hours-href") !== "").toBe(link);
  });

  it("lets owners edit without a staff permission list", () => {
    render(<DeliveryAdmin businessId={1} />);
    expect(screen.getByTestId("delivery-settings")).toHaveAttribute(
      "data-can-edit",
      "true",
    );
    expect(tabNames()).toHaveLength(5);
  });

  it("renders delivery tabs", () => {
    render(<DeliveryAdmin businessId={1} />);

    // Tab labels come from mocked translation (returns the key).
    expect(
      screen.getByRole("tab", {
        name: /deliverySettings\.dispatch\.tabs\.configuration/,
      })
    ).toBeInTheDocument();
    expect(
      screen.getByRole("tab", {
        name: /deliverySettings\.dispatch\.tabs\.dispatch/,
      })
    ).toBeInTheDocument();
    expect(
      screen.getByRole("tab", {
        name: /deliverySettings\.dispatch\.tabs\.drivers/,
      })
    ).toBeInTheDocument();
    expect(
      screen.getByRole("tab", {
        name: /deliverySettings\.dispatch\.tabs\.performance/,
      })
    ).toBeInTheDocument();
  });

  it("shows Configuration content by default", () => {
    render(<DeliveryAdmin businessId={1} />);
    expect(screen.getByTestId("delivery-settings")).toBeInTheDocument();
  });

  it("switching to Dispatch tab shows DispatchConsole", async () => {
    render(<DeliveryAdmin businessId={1} />);

    const dispatchTab = screen.getByRole("tab", {
      name: /deliverySettings\.dispatch\.tabs\.dispatch/,
    });
    fireEvent.click(dispatchTab);

    await waitFor(() =>
      expect(screen.getByTestId("dispatch-console")).toBeInTheDocument()
    );
  });

  it("keeps the highlighted pill in sync with the rendered sub-tab", async () => {
    render(<DeliveryAdmin businessId={1} />);

    fireEvent.click(
      screen.getByRole("tab", {
        name: /deliverySettings\.dispatch\.tabs\.history/,
      }),
    );
    await waitFor(() =>
      expect(screen.getByTestId("delivery-history")).toBeInTheDocument(),
    );
    expect(
      screen.getByRole("tab", {
        name: /deliverySettings\.dispatch\.tabs\.history/,
      }),
    ).toHaveAttribute("aria-selected", "true");
    expect(
      screen.getByRole("tab", {
        name: /deliverySettings\.dispatch\.tabs\.dispatch/,
      }),
    ).toHaveAttribute("aria-selected", "false");

    fireEvent.click(
      screen.getByRole("tab", {
        name: /deliverySettings\.dispatch\.tabs\.dispatch/,
      }),
    );
    await waitFor(() =>
      expect(screen.getByTestId("dispatch-console")).toBeInTheDocument(),
    );
    expect(
      screen.getByRole("tab", {
        name: /deliverySettings\.dispatch\.tabs\.dispatch/,
      }),
    ).toHaveAttribute("aria-selected", "true");
    expect(screen.queryByTestId("delivery-history")).not.toBeInTheDocument();
  });

  it("switching to Drivers tab shows DriversManager", async () => {
    render(<DeliveryAdmin businessId={1} />);

    const driversTab = screen.getByRole("tab", {
      name: /deliverySettings\.dispatch\.tabs\.drivers/,
    });
    fireEvent.click(driversTab);

    await waitFor(() =>
      expect(screen.getByTestId("drivers-manager")).toBeInTheDocument()
    );
  });
});
