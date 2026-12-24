/** @jest-environment jsdom */
import { act, renderHook, waitFor } from "@testing-library/react";
import {
  onlineManager,
  QueryClient,
  QueryClientProvider,
} from "@tanstack/react-query";
import React from "react";

import { useHashTabs } from "@/hooks/useHashTabs";
import { createAppQueryClient } from "@/lib/createAppQueryClient";
import { useBusinessPageData, normalizeExternalPartnerLinks } from "@/hooks/useBusinessPageData";
import { guestDeliveryApi } from "@/api/delivery";
import { guestReservationAPI } from "@/api/reservations";
import { getBusinessGoogleDetails } from "@/api/googleReviews";
import { getBusinessMenuByCustomUrl } from "@/api/publicBusiness";
import { asDollars } from "@/types/money";
import { logError } from "@/utils/errorLogger";

jest.mock("@/api/delivery");
jest.mock("@/api/publicBusiness", () => ({
  getBusinessMenuByCustomUrl: jest
    .fn()
    .mockResolvedValue({ categories: [], offers: [], bundles: [] }),
}));
jest.mock("@/api/reservations", () => ({
  guestReservationAPI: {
    getSettings: jest
      .fn()
      .mockResolvedValue({ enabled: false, external_partner_links: [] }),
  },
}));
jest.mock("@/api/googleReviews", () => ({
  getBusinessGoogleDetails: jest.fn(),
}));
jest.mock("@/utils/errorLogger", () => ({
  logError: jest.fn(),
}));

const mockGet = guestDeliveryApi.getSettings as jest.MockedFunction<
  typeof guestDeliveryApi.getSettings
>;
const mockGetGoogleDetails = getBusinessGoogleDetails as jest.MockedFunction<
  typeof getBusinessGoogleDetails
>;
const mockGetBusinessMenu = getBusinessMenuByCustomUrl as jest.MockedFunction<
  typeof getBusinessMenuByCustomUrl
>;
const mockLogError = logError as jest.MockedFunction<typeof logError>;

const wrapper = ({ children }: { children: React.ReactNode }) => {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false, gcTime: 0 } },
  });
  return React.createElement(QueryClientProvider, { client: qc }, children);
};

const baseSettings = {
  business_id: 1,
  delivery_enabled: false,
  in_house_delivery_enabled: false,
  third_party_enabled: false,
  external_partner_links: [],
  zones: [],
  partner_fallback_available: false,
  payment_mode: "cash_on_delivery" as const,
  online_payment_available: false,
  flat_delivery_fee: asDollars(0),
  free_delivery_minimum: asDollars(0),
  minimum_order_amount: asDollars(0),
  estimated_prep_time: 0,
  max_concurrent_deliveries: 0,
  delivery_hours_same_as_business: true,
  auto_assign_drivers: false,
};

const validPartner = {
  name: "Talabat",
  url: "https://talabat.com/x",
  provider_key: "talabat",
};

describe("useBusinessPageData — es-AR menu language", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockGet.mockResolvedValue(baseSettings);
  });

  it("requests the guest menu with es-AR (does not collapse to en)", async () => {
    mockGetBusinessMenu.mockResolvedValueOnce({
      categories: [],
      offers: [],
      bundles: [],
    });

    renderHook(() => useBusinessPageData(1, "biz", "es-AR", false, ""), {
      wrapper,
    });

    await waitFor(() => {
      expect(mockGetBusinessMenu).toHaveBeenCalledWith("biz", "es-AR");
    });
  });
});

describe("useBusinessPageData — feature tab readiness", () => {
  beforeEach(() => {
    jest.clearAllMocks();
  });

  it("stays unready until delivery and reservation settings settle", async () => {
    let resolveDelivery: (value: typeof baseSettings) => void = () => {};
    mockGet.mockReturnValue(
      new Promise<typeof baseSettings>((resolve) => {
        resolveDelivery = resolve;
      }),
    );

    const { result } = renderHook(
      () => useBusinessPageData(1, "biz", "en", false, ""),
      { wrapper },
    );

    expect(result.current.featureTabsReady).toBe(false);

    await act(async () => {
      resolveDelivery(baseSettings);
    });

    await waitFor(() => expect(result.current.featureTabsReady).toBe(true));
    expect(result.current.deliverySettingsLoading).toBe(false);
    expect(result.current.reservationSettingsLoading).toBe(false);
  });
});

describe("useBusinessPageData — settings request failures", () => {
  const mockReservations = guestReservationAPI.getSettings as jest.Mock;
  const render = () =>
    renderHook(() => useBusinessPageData(1, "biz", "en", false, ""), {
      wrapper,
    });

  beforeEach(() => {
    jest.clearAllMocks();
  });

  it("reports a failure instead of a disabled feature, and recovers on retry", async () => {
    mockGet.mockRejectedValueOnce(new Error("Network Error"));
    mockReservations.mockRejectedValueOnce(
      Object.assign(new Error("busy"), { status: 429 }),
    );
    const { result } = render();
    await waitFor(() => expect(result.current.featureTabsReady).toBe(true));
    expect(result.current.deliverySettingsFailed).toBe(true);
    expect(result.current.reservationSettingsFailed).toBe(true);

    mockGet.mockResolvedValueOnce({
      ...baseSettings,
      delivery_enabled: true,
      in_house_delivery_enabled: true,
    });
    mockReservations.mockResolvedValueOnce({
      enabled: true,
      external_partner_links: [],
    });
    act(() => {
      result.current.retryDeliverySettings();
      result.current.retryReservationSettings();
    });
    await waitFor(() => expect(result.current.deliveryEnabled).toBe(true));
    await waitFor(() => expect(result.current.reservationsEnabled).toBe(true));
    expect(result.current.deliverySettingsFailed).toBe(false);
    expect(result.current.reservationSettingsFailed).toBe(false);
  });

  it("treats a missing venue feature (404) as disabled, not as a failure", async () => {
    const missing = Object.assign(new Error("not found"), { status: 404 });
    mockGet.mockRejectedValueOnce(missing);
    mockReservations.mockRejectedValueOnce(missing);
    const { result } = render();
    await waitFor(() => expect(result.current.featureTabsReady).toBe(true));
    expect(result.current.deliverySettingsFailed).toBe(false);
    expect(result.current.reservationSettingsFailed).toBe(false);
    expect(result.current.deliveryEnabled).toBe(false);
    expect(result.current.reservationsEnabled).toBe(false);
  });
});

describe("useBusinessPageData — settings requests while offline", () => {
  const mockReservations = guestReservationAPI.getSettings as jest.Mock;

  // The app's own query client, and the tabs as the venue page builds them.
  const renderReservationsLink = () => {
    window.history.replaceState(null, "", "#reservations");
    const client = createAppQueryClient();
    return renderHook(
      () => {
        const data = useBusinessPageData(1, "biz", "en", false, "");
        const validTabs = ["about", "menu"];
        if (
          data.deliveryEnabled ||
          data.deliverySettingsLoading ||
          data.deliverySettingsFailed
        )
          validTabs.push("delivery");
        if (
          data.reservationsEnabled ||
          data.reservationSettingsLoading ||
          data.reservationSettingsFailed
        )
          validTabs.push("reservations");
        const { activeTab } = useHashTabs({
          validTabs,
          tabsReady: data.featureTabsReady,
        });
        return { ...data, validTabs, activeTab };
      },
      {
        wrapper: ({ children }: { children: React.ReactNode }) =>
          React.createElement(QueryClientProvider, { client }, children),
      },
    );
  };
  type Result = ReturnType<typeof renderReservationsLink>["result"];

  const expectRetryPanels = (result: Result) => {
    expect(result.current.deliverySettingsFailed).toBe(true);
    expect(result.current.reservationSettingsFailed).toBe(true);
    expect(result.current.validTabs).toEqual([
      "about",
      "menu",
      "delivery",
      "reservations",
    ]);
    expect(result.current.activeTab).toBe("reservations");
    expect(window.location.hash).toBe("#reservations");
  };
  const succeed = () => {
    mockGet.mockResolvedValue({
      ...baseSettings,
      delivery_enabled: true,
      in_house_delivery_enabled: true,
    });
    mockReservations.mockResolvedValue({
      enabled: true,
      external_partner_links: [],
    });
  };
  const expectRecovered = async (result: Result) => {
    await waitFor(() => expect(result.current.deliveryEnabled).toBe(true));
    await waitFor(() => expect(result.current.reservationsEnabled).toBe(true));
    expect(result.current.deliverySettingsFailed).toBe(false);
    expect(result.current.reservationSettingsFailed).toBe(false);
    expect(result.current.activeTab).toBe("reservations");
  };

  beforeEach(() => {
    jest.clearAllMocks();
    mockGet.mockRejectedValue(new Error("Network Error"));
    mockReservations.mockRejectedValue(new Error("Network Error"));
  });

  afterEach(() => {
    act(() => onlineManager.setOnline(true));
    mockGet.mockReset();
    mockReservations
      .mockReset()
      .mockResolvedValue({ enabled: false, external_partner_links: [] });
    window.history.replaceState(null, "", "/");
  });

  it("keeps the tab when the signal drops during the first load, and recovers by itself", async () => {
    const { result } = renderReservationsLink();
    act(() => onlineManager.setOnline(false));
    // The first attempt fails; the automatic retry waits for a connection.
    await waitFor(
      () => expect(result.current.featureTabsReady).toBe(true),
      { timeout: 4000 },
    );
    expect(mockReservations).toHaveBeenCalledTimes(1);
    expectRetryPanels(result);

    succeed();
    act(() => onlineManager.setOnline(true));
    await expectRecovered(result);
  });

  it("keeps the Try again panel when it is tapped offline", async () => {
    const { result } = renderReservationsLink();
    await waitFor(
      () => expect(result.current.featureTabsReady).toBe(true),
      { timeout: 4000 },
    );
    expectRetryPanels(result);

    act(() => onlineManager.setOnline(false));
    await act(async () => {
      result.current.retryDeliverySettings();
      result.current.retryReservationSettings();
      // React Query tells its observers in a later timer.
      await new Promise((resolve) => setTimeout(resolve, 20));
    });
    expectRetryPanels(result);

    succeed();
    act(() => onlineManager.setOnline(true));
    await expectRecovered(result);
  });
});

describe("useBusinessPageData — delivery flag truth table", () => {
  beforeEach(() => {
    jest.clearAllMocks();
  });

  it.each([
    {
      delivery: false,
      inHouse: true,
      thirdParty: true,
      links: [validPartner],
      directExpected: false,
      partnersExpected: 0,
    },
    {
      delivery: true,
      inHouse: false,
      thirdParty: false,
      links: [],
      directExpected: false,
      partnersExpected: 0,
    },
    {
      delivery: true,
      inHouse: true,
      thirdParty: false,
      links: [],
      directExpected: true,
      partnersExpected: 0,
    },
    {
      delivery: true,
      inHouse: false,
      thirdParty: true,
      links: [validPartner],
      directExpected: false,
      partnersExpected: 1,
    },
    {
      delivery: true,
      inHouse: true,
      thirdParty: true,
      links: [validPartner],
      directExpected: true,
      partnersExpected: 1,
    },
  ])(
    "d=$delivery h=$inHouse 3p=$thirdParty -> direct=$directExpected partners=$partnersExpected",
    async (tc) => {
      mockGet.mockResolvedValueOnce({
        ...baseSettings,
        delivery_enabled: tc.delivery,
        in_house_delivery_enabled: tc.inHouse,
        third_party_enabled: tc.thirdParty,
        external_partner_links: tc.links,
      });

      const { result } = renderHook(
        () => useBusinessPageData(1, "biz", "en", false, ""),
        { wrapper },
      );

      await waitFor(() => expect(mockGet).toHaveBeenCalled());
      await waitFor(() => expect(result.current.deliverySettings).not.toBeNull());

      expect(result.current.deliveryEnabled).toBe(tc.directExpected);
      expect(result.current.deliveryPartnerLinks).toHaveLength(tc.partnersExpected);
    },
  );

  it("does not log decorative Google rating failures", async () => {
    mockGet.mockResolvedValueOnce(baseSettings);
    mockGetGoogleDetails.mockRejectedValueOnce(new Error("place details failed"));

    const { result } = renderHook(
      () => useBusinessPageData(1, "biz", "en", true, "place-id"),
      { wrapper },
    );

    await waitFor(() => expect(mockGetGoogleDetails).toHaveBeenCalledWith("biz"));
    await waitFor(() => expect(result.current.deliverySettings).not.toBeNull());

    expect(result.current.googleRating).toBeNull();
    expect(mockLogError).not.toHaveBeenCalledWith(
      expect.anything(),
      "useBusinessPageData",
      "loadGoogleRating",
    );
  });
});

describe("useBusinessPageData — authoritative menu orderability", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    mockGet.mockResolvedValue(baseSettings);
  });

  it("preserves the backend item_orderability projection", async () => {
    mockGetBusinessMenu.mockResolvedValueOnce({
      categories: [
        {
          name: "Mains",
          description: "",
          items: [
            {
              id: "steak",
              name: "Steak Plate",
              description: "",
              price: asDollars(25),
              is_available: true,
            },
          ],
        },
      ],
      menu: {
        item_orderability: {
          steak: { state: "inventory_out", orderable: false },
        },
      },
      offers: [],
      bundles: [],
    });

    const { result } = renderHook(
      () => useBusinessPageData(1, "biz", "en", false, ""),
      { wrapper },
    );

    await waitFor(() =>
      expect(result.current.itemOrderability).toEqual({
        steak: { state: "inventory_out", orderable: false },
      }),
    );
  });

  it("excludes an inventory-blocked item from popular items even when its manual flag is true", async () => {
    mockGetBusinessMenu.mockResolvedValueOnce({
      categories: [
        {
          name: "Mains",
          description: "",
          items: [
            {
              id: "steak",
              name: "Steak Plate",
              description: "",
              price: asDollars(25),
              is_available: true,
            },
          ],
        },
      ],
      menu: {
        item_orderability: {
          steak: { state: "inventory_out", orderable: false },
        },
      },
      offers: [],
      bundles: [],
    });

    const { result } = renderHook(
      () => useBusinessPageData(1, "biz", "en", false, ""),
      { wrapper },
    );

    await waitFor(() => expect(mockGetBusinessMenu).toHaveBeenCalled());
    await waitFor(() => expect(result.current.menuLoading).toBe(false));
    expect(result.current.popularItems).toEqual([]);
  });

  it("refreshes the authoritative projection after the guest cache interval", async () => {
    jest.useFakeTimers();
    mockGetBusinessMenu
      .mockResolvedValueOnce({
        categories: [],
        menu: { item_orderability: { steak: { state: "available", orderable: true } } },
        offers: [],
        bundles: [],
      })
      .mockResolvedValueOnce({
        categories: [],
        menu: { item_orderability: { steak: { state: "inventory_out", orderable: false } } },
        offers: [],
        bundles: [],
      });

    try {
      const { result } = renderHook(
        () => useBusinessPageData(1, "biz", "en", false, ""),
        { wrapper },
      );

      await act(async () => {
        await Promise.resolve();
      });
      expect(mockGetBusinessMenu).toHaveBeenCalledTimes(1);

      await act(async () => {
        jest.advanceTimersByTime(60_000);
        await Promise.resolve();
      });
      await act(async () => {
        jest.advanceTimersByTime(0);
        await Promise.resolve();
      });

      expect(mockGetBusinessMenu).toHaveBeenCalledTimes(2);
      expect(result.current.itemOrderability.steak).toEqual({
        state: "inventory_out",
        orderable: false,
      });
    } finally {
      jest.useRealTimers();
    }
  });

  it("does not schedule menu refetch when pollMenu is false", async () => {
    jest.useFakeTimers();
    mockGetBusinessMenu.mockResolvedValue({
      categories: [],
      offers: [],
      bundles: [],
    });

    try {
      renderHook(
        () =>
          useBusinessPageData(1, "biz", "en", false, "", {
            pollMenu: false,
          }),
        { wrapper },
      );

      await act(async () => {
        await Promise.resolve();
      });
      expect(mockGetBusinessMenu).toHaveBeenCalledTimes(1);

      await act(async () => {
        jest.advanceTimersByTime(15_000);
        await Promise.resolve();
      });

      expect(mockGetBusinessMenu).toHaveBeenCalledTimes(1);
    } finally {
      jest.useRealTimers();
    }
  });

  it("does not mark an initial failed fetch as an authoritative empty snapshot", async () => {
    mockGetBusinessMenu.mockRejectedValueOnce(new Error("temporary network failure"));

    const { result } = renderHook(
      () => useBusinessPageData(1, "biz", "en", false, ""),
      { wrapper },
    );

    await waitFor(() => expect(mockGetBusinessMenu).toHaveBeenCalled());
    await waitFor(() => expect(result.current.menuLoading).toBe(false));
    expect(result.current.menuSnapshotAuthoritative).toBe(false);
  });

  it("retains the last authoritative projection when a background refresh fails", async () => {
    jest.useFakeTimers();
    mockGetBusinessMenu
      .mockResolvedValueOnce({
        categories: [],
        menu: { item_orderability: { steak: { state: "available", orderable: true } } },
        offers: [],
        bundles: [],
      })
      .mockRejectedValueOnce(new Error("temporary refresh failure"));

    try {
      const { result } = renderHook(
        () => useBusinessPageData(1, "biz", "en", false, ""),
        { wrapper },
      );
      await act(async () => {
        await Promise.resolve();
      });
      await act(async () => {
        jest.advanceTimersByTime(0);
        await Promise.resolve();
      });
      expect(result.current.menuSnapshotAuthoritative).toBe(true);

      await act(async () => {
        jest.advanceTimersByTime(60_000);
        await Promise.resolve();
      });
      await act(async () => {
        jest.advanceTimersByTime(0);
        await Promise.resolve();
      });

      expect(mockGetBusinessMenu).toHaveBeenCalledTimes(2);
      expect(result.current.menuSnapshotAuthoritative).toBe(true);
      expect(result.current.itemOrderability.steak).toEqual({
        state: "available",
        orderable: true,
      });
    } finally {
      jest.useRealTimers();
    }
  });
});

describe("normalizeExternalPartnerLinks — unit tests (Task 7)", () => {
  it("drops links with empty url", () => {
    const result = normalizeExternalPartnerLinks([
      { name: "OpenTable", url: "", provider_key: "opentable" },
    ]);
    expect(result).toEqual([]);
  });

  it("drops bare OpenTable/Resy homepages without a venue path", () => {
    const result = normalizeExternalPartnerLinks([
      { name: "OpenTable", url: "https://www.opentable.com", provider_key: "opentable" },
      { name: "OpenTable", url: "https://www.opentable.com/", provider_key: "opentable" },
      { name: "Resy", url: "https://resy.com", provider_key: "resy" },
    ]);
    expect(result).toEqual([]);
  });

  it("keeps a custom link to a whole site or to a path ending in -demo", () => {
    const result = normalizeExternalPartnerLinks([
      { name: "Order", url: "https://order.marios.com", icon_url: "/media/a.png" },
      { name: "Book", url: "https://book.test/marios-demo", icon_url: "/media/b.png" },
    ]);
    expect(result.map((link) => link.name)).toEqual(["Order", "Book"]);
  });

  it("keeps a branded link to a venue's own subdomain of the provider", () => {
    expect(
      normalizeExternalPartnerLinks([
        { name: "Deliveroo", url: "https://marios.deliveroo.co.uk/", provider_key: "deliveroo" },
        { name: "Deliveroo", url: "https://www.deliveroo.co.uk/", provider_key: "deliveroo" },
      ]).map((link) => link.url),
    ).toEqual(["https://marios.deliveroo.co.uk/"]);
  });

  it("never keeps a custom link that is not http or https", () => {
    expect(
      normalizeExternalPartnerLinks([
        { name: "X", url: "javascript:alert(1)", icon_url: "/media/a.png" },
      ]),
    ).toEqual([]);
  });

  it("drops links with no provider_key and no icon_url", () => {
    const result = normalizeExternalPartnerLinks([
      { name: "Resy", url: "https://resy.com/x" },
    ]);
    expect(result).toEqual([]);
  });

  it("keeps a fully-configured operator link", () => {
    const result = normalizeExternalPartnerLinks([
      { name: "Uber Eats", url: "https://www.ubereats.com/store/foo", provider_key: "ubereats" },
    ]);
    expect(result).toHaveLength(1);
    expect(result[0].url).toBe("https://www.ubereats.com/store/foo");
  });

  it("drops obvious demo-slug placeholder urls", () => {
    const result = normalizeExternalPartnerLinks([
      { name: "OpenTable", url: "https://www.opentable.com/r/acme-demo", provider_key: "opentable" },
      { name: "Resy", url: "https://resy.com/cities/foo/acme-demo", provider_key: "resy" },
    ]);
    expect(result).toEqual([]);
  });

  it("does not block a real slug that starts with demo- (only trailing -demo is blocked)", () => {
    const result = normalizeExternalPartnerLinks([
      { name: "Demo Kitchen", url: "https://www.opentable.com/r/demo-kitchen", provider_key: "opentable" },
    ]);
    expect(result).toHaveLength(1);
  });

  it("drops a -demo slug with a trailing query string", () => {
    const result = normalizeExternalPartnerLinks([
      { name: "UberEats", url: "https://www.ubereats.com/store/mara-core-kitchen-demo?utm_source=test", provider_key: "ubereats" },
    ]);
    expect(result).toEqual([]);
  });
});
