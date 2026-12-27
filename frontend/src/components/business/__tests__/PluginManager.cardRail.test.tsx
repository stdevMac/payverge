/** @jest-environment jsdom */

import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";

import PluginManager from "@/components/business/PluginManager";
import { pluginAPI } from "@/api/plugins";
import { setInstanceForTests } from "@/hooks/useInstance";
import { parseInstanceInfo } from "@/lib/instance/instanceInfo";
import { businessApi } from "@/api/business";
import { PLUGIN } from "@/constants/plugins";

jest.mock("@/api/plugins", () => ({
  pluginAPI: {
    protected: { getAllPlugins: jest.fn() },
    business: {
      getBusinessPlugins: jest.fn(),
      getPluginConfig: jest.fn(),
      enablePlugin: jest.fn(),
      updatePluginConfig: jest.fn(),
      disablePlugin: jest.fn(),
    },
    utils: {
      getTranslatedContent: (plugin: { display_name?: string; description?: string; message?: string }, fieldName: string) => {
        if (fieldName === "display_name") return plugin.display_name;
        if (fieldName === "message") return plugin.message || plugin.description;
        return plugin.description;
      },
      getTranslatedFeatures: () => [],
    },
  },
}));

let mockSearch = "";
jest.mock("next/navigation", () => ({
  useSearchParams: () => new URLSearchParams(mockSearch),
}));

jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => ({
    hasAccess: true,
    loading: false,
  }),
}));

let mockIsStaff = false;
jest.mock("@/contexts/StaffPermissionsContext", () => ({
  useStaffPermissionsContext: () => ({ isStaff: mockIsStaff, permissions: [] }),
}));

jest.mock("@/api/business", () => ({
  businessApi: {
    getBusiness: jest.fn(),
  },
}));

jest.mock("@/components/business/plugins/PluginConfigFactory", () => ({
  __esModule: true,
  default: () => <div>Plugin configuration</div>,
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => {
    const map: Record<string, string> = {
      "businessDashboard.dashboard.pluginManager.title": "Plugins",
      "businessDashboard.dashboard.pluginManager.subtitle": "Integrations",
      "businessDashboard.dashboard.pluginManager.enable": "Enable",
      "businessDashboard.dashboard.pluginManager.configure": "Configure",
      "businessDashboard.dashboard.pluginManager.plugin": "plugin",
      "businessDashboard.dashboard.pluginManager.plugins": "plugins",
      "businessDashboard.dashboard.pluginManager.categories.payment":
        "Payment Processing",
      "businessDashboard.dashboard.pluginManager.showing":
        "Showing {visible} of {total}",
      "businessDashboard.dashboard.pluginManager.status.available": "Available",
      "businessDashboard.dashboard.pluginManager.status.enabled": "Enabled",
      "businessDashboard.dashboard.pluginManager.status.ready": "Ready to enable",
      "businessDashboard.dashboard.pluginManager.status.configured":
        "Configured",
      "businessDashboard.dashboard.pluginManager.cardRailCallout.description":
        "Cash works today. Turn on {name} to take cards.",
      "businessDashboard.dashboard.pluginManager.cardsNotOffered":
        "Card payments are not switched on for this server.",
      "businessDashboard.dashboard.pluginManager.cardRailCallout.action":
        "Enable {name}",
    };
    return map[key] ?? key;
  },
}));

jest.mock("@nextui-org/react", () => {
  const React = jest.requireActual("react");
  return {
    Image: ({ alt }: { alt?: string }) => <span aria-label={alt} />,
    Tooltip: ({ children }: { children: React.ReactNode }) => <>{children}</>,
    Modal: ({
      children,
      isOpen,
    }: {
      children: React.ReactNode;
      isOpen?: boolean;
    }) => (isOpen ? <div data-testid="plugin-config-modal">{children}</div> : null),
    ModalContent: ({ children }: { children: React.ReactNode }) => (
      <div>{children}</div>
    ),
    ModalHeader: ({ children }: { children: React.ReactNode }) => (
      <div>{children}</div>
    ),
    ModalBody: ({ children }: { children: React.ReactNode }) => (
      <div>{children}</div>
    ),
    useDisclosure: () => {
      const [isOpen, setIsOpen] = React.useState(false);
      return {
        isOpen,
        onOpen: () => setIsOpen(true),
        onClose: () => setIsOpen(false),
      };
    },
  };
});

jest.mock("react-hot-toast", () => ({
  success: jest.fn(),
  error: jest.fn(),
}));

const paymentPlugins = [
  {
    id: 1,
    name: PLUGIN.usdcPayment,
    display_name: "USDC Payment",
    description: "Optional crypto rail",
    message: "Optional crypto rail",
    image: "",
    is_active: true,
    coming_soon: false,
    category: "payment",
    version: "1.0.0",
    features: "[]",
    config_schema: "{}",
    created_at: "",
    updated_at: "",
  },
  {
    id: 2,
    name: PLUGIN.mercadopago,
    display_name: "MercadoPago",
    description: "Cards and local checkout",
    message: "Cards and local checkout",
    image: "",
    is_active: true,
    coming_soon: false,
    category: "payment",
    version: "1.0.0",
    features: "[]",
    config_schema: "{}",
    created_at: "",
    updated_at: "",
  },
];

// The root layout seeds this in the app; without it the page would ask the network.
beforeAll(() =>
  setInstanceForTests(
    parseInstanceInfo({
      product_name: "Payverge",
      registration_mode: "open",
      features: { crypto: true, email: true, telegram: true },
    }),
  ),
);

describe("PluginManager card rail honesty", () => {
  const venueIn = (country?: string) =>
    (businessApi.getBusiness as jest.Mock).mockResolvedValue({
      id: 42,
      name: "Cafe",
      address: { country },
    });

  beforeEach(() => {
    jest.clearAllMocks();
    mockSearch = "";
    mockIsStaff = false;
    window.history.replaceState({}, "", "/business/42/dashboard?tab=plugins");
    venueIn("AR");
    (pluginAPI.business.getPluginConfig as jest.Mock).mockResolvedValue({
      config: {},
    });
    (pluginAPI.protected.getAllPlugins as jest.Mock).mockResolvedValue({
      plugins: paymentPlugins,
    });
    (pluginAPI.business.getBusinessPlugins as jest.Mock).mockResolvedValue({
      plugins: [
        { plugin_id: 1, is_enabled: true, config: "{}" },
        { plugin_id: 2, is_enabled: false, config: "{}" },
      ],
    });
  });

  it("lists Mercado Pago first in Argentina, keeps it available, and does not auto-enable", async () => {
    render(<PluginManager businessId="42" />);

    expect(await screen.findByText("MercadoPago")).toBeInTheDocument();
    const headings = screen.getAllByRole("heading", { level: 3 });
    expect(headings[0]).toHaveTextContent("MercadoPago");
    expect(headings[1]).toHaveTextContent("USDC Payment");

    expect(screen.getByTestId("card-rail-callout")).toHaveTextContent(
      "Cash works today. Turn on MercadoPago to take cards.",
    );
    expect(
      screen.getByRole("button", { name: "Enable MercadoPago" }),
    ).toBeInTheDocument();

    const cardButtons = screen.getAllByRole("button", { name: "Enable" });
    expect(cardButtons.length).toBeGreaterThan(0);

    fireEvent.click(screen.getByRole("button", { name: "Enable MercadoPago" }));
    expect(await screen.findByTestId("plugin-config-modal")).toBeInTheDocument();
    expect(pluginAPI.business.enablePlugin).not.toHaveBeenCalled();
  });

  it("shows a manager the payment providers, but leaves them to the owner", async () => {
    mockIsStaff = true;
    mockSearch = `plugin=${PLUGIN.mercadopago}`;
    render(<PluginManager businessId="42" />);
    expect(await screen.findByText("MercadoPago")).toBeInTheDocument();
    expect(
      screen.getAllByText(
        "businessDashboard.dashboard.pluginManager.ownerOnly",
      ),
    ).toHaveLength(2);
    expect(screen.queryByRole("button", { name: /Enable|Configure/ })).toBeNull();
    expect(screen.queryByTestId("card-rail-callout")).toBeNull();
    expect(screen.queryByTestId("plugin-config-modal")).toBeNull();
  });

  it("hides the card-rail callout once a card processor is enabled", async () => {
    (pluginAPI.business.getBusinessPlugins as jest.Mock).mockResolvedValue({
      plugins: [
        { plugin_id: 1, is_enabled: true, config: "{}" },
        { plugin_id: 2, is_enabled: true, config: "{}" },
      ],
    });

    render(<PluginManager businessId="42" />);
    expect(await screen.findByText("MercadoPago")).toBeInTheDocument();
    expect(screen.queryByTestId("card-rail-callout")).not.toBeInTheDocument();
  });

  const stripe = {
    ...paymentPlugins[1],
    id: 3,
    name: PLUGIN.stripe,
    display_name: "Stripe",
  };

  it.each(["US", undefined])(
    "suggests Stripe, not Mercado Pago, for a venue in %s",
    async (country) => {
      venueIn(country);
      (pluginAPI.protected.getAllPlugins as jest.Mock).mockResolvedValue({
        plugins: [...paymentPlugins, stripe],
      });
      render(<PluginManager businessId="42" />);

      expect(await screen.findByTestId("card-rail-callout")).toHaveTextContent(
        "Cash works today. Turn on Stripe to take cards.",
      );
      expect(screen.queryByRole("button", { name: "Enable MercadoPago" })).toBeNull();
      const names = screen
        .getAllByRole("heading", { level: 3 })
        .map((heading) => heading.textContent);
      expect(names).toEqual(["Stripe", "MercadoPago", "USDC Payment"]);
    },
  );

  it("suggests nothing when the only provider does not serve the country", async () => {
    venueIn("US");
    render(<PluginManager businessId="42" />);
    expect(await screen.findByText("MercadoPago")).toBeInTheDocument();
    expect(screen.queryByTestId("card-rail-callout")).toBeNull();
  });

  it("says so when the server offers no card provider", async () => {
    (pluginAPI.protected.getAllPlugins as jest.Mock).mockResolvedValue({
      plugins: [paymentPlugins[0]],
    });
    render(<PluginManager businessId="42" />);
    expect(await screen.findByTestId("cards-not-offered")).toHaveTextContent(
      "Card payments are not switched on for this server.",
    );
    expect(screen.queryByTestId("card-rail-callout")).toBeNull();
  });

  it("shows owners no version numbers", async () => {
    render(<PluginManager businessId="42" />);
    expect(await screen.findByText("MercadoPago")).toBeInTheDocument();
    expect(screen.queryByText(/v1\.0\.0/)).toBeNull();
    fireEvent.click(
      screen.getByRole("button", { name: /viewMode\.list$/ }),
    );
    expect(screen.queryByText(/v1\.0\.0/)).toBeNull();
  });

  it("opens the provider named in ?plugin= once and cleans the address", async () => {
    mockSearch = "tab=plugins&plugin=mercadopago";
    window.history.replaceState({}, "", `/business/42/dashboard?${mockSearch}`);
    render(<PluginManager businessId="42" />);

    expect(await screen.findByTestId("plugin-config-modal")).toBeInTheDocument();
    expect(pluginAPI.business.getPluginConfig).toHaveBeenCalledTimes(1);
    expect(pluginAPI.business.getPluginConfig).toHaveBeenCalledWith("42", 2);
    expect(window.location.search).toBe("?tab=plugins");
  });

  it("ignores a ?plugin= this server does not offer", async () => {
    mockSearch = "tab=plugins&plugin=paypal";
    window.history.replaceState({}, "", `/business/42/dashboard?${mockSearch}`);
    render(<PluginManager businessId="42" />);

    expect(await screen.findByText("MercadoPago")).toBeInTheDocument();
    expect(screen.queryByTestId("plugin-config-modal")).toBeNull();
    expect(window.location.search).toBe("?tab=plugins");
  });
});
