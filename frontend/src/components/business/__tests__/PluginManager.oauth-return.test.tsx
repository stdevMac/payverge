/** @jest-environment jsdom */

import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

import PluginManager from "@/components/business/PluginManager";
import { pluginAPI } from "@/api/plugins";
import { setInstanceForTests } from "@/hooks/useInstance";
import { parseInstanceInfo } from "@/lib/instance/instanceInfo";
import toast from "react-hot-toast";

jest.mock("@/api/plugins", () => ({
  pluginAPI: {
    protected: { getAllPlugins: jest.fn() },
    business: {
      getBusinessPlugins: jest.fn(),
      getPluginConfig: jest.fn(),
      enablePlugin: jest.fn(),
      updatePluginConfig: jest.fn(),
      disablePlugin: jest.fn(),
      testPluginConnection: jest.fn(),
    },
    utils: {
      getTranslatedContent: (plugin: any, fieldName: string) => {
        if (fieldName === "display_name") return plugin.display_name;
        if (fieldName === "description") return plugin.description;
        if (fieldName === "features") return plugin.features || "[]";
        return plugin.description;
      },
      getTranslatedFeatures: (plugin: any) => JSON.parse(plugin.features || "[]"),
    },
  },
}));

jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => ({ hasAccess: true, loading: false }),
}));

jest.mock("@/api/business", () => ({
  businessApi: {
    getBusiness: jest.fn().mockResolvedValue({ id: 42, name: "Cafe" }),
  },
}));

jest.mock("@/components/business/plugins/PluginConfigFactory", () => ({
  __esModule: true,
  default: ({ onConfigChange, onDisconnected }: any) => (
    <div>
      <button onClick={() => onConfigChange({ edited: true })}>edit</button>
      <button onClick={onDisconnected}>disconnected</button>
    </div>
  ),
}));

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => {
    if (key.includes("oauthConnect")) return key;
    const leaf = key.split(".").pop() || key;
    const translations: Record<string, string> = {
      configure: "Configure",
      button: "Test connection",
      testing: "Testing…",
      ok: "Connection successful.",
    };
    return translations[leaf] || leaf;
  },
}));

jest.mock("@nextui-org/react", () => {
  const React = jest.requireActual("react");
  return {
    Image: ({ alt }: any) => <span aria-label={alt} />,
    Tooltip: ({ children }: any) => <>{children}</>,
    Modal: ({ children, isOpen }: any) =>
      isOpen ? <div data-testid="plugin-config-modal">{children}</div> : null,
    ModalContent: ({ children }: any) => <div>{children}</div>,
    ModalHeader: ({ children }: any) => <div>{children}</div>,
    ModalBody: ({ children }: any) => <div>{children}</div>,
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
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));

const stripePlugin = {
  id: 1,
  name: "stripe",
  display_name: "Stripe",
  description: "Card payments",
  image: "",
  price: "0",
  is_active: true,
  coming_soon: false,
  category: "payment",
  version: "1.0.0",
  features: `["Cards"]`,
  config_schema: `{}`,
  created_at: "",
  updated_at: "",
};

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

describe("PluginManager payment connections", () => {
  beforeEach(() => {
    jest.clearAllMocks();
    window.history.replaceState({}, "", "/business/42/dashboard?tab=plugins");
    (pluginAPI.protected.getAllPlugins as jest.Mock).mockResolvedValue({
      plugins: [stripePlugin],
    });
    (pluginAPI.business.getBusinessPlugins as jest.Mock).mockResolvedValue({
      plugins: [{ plugin_id: 1, is_enabled: true, config: "{}" }],
    });
    (pluginAPI.business.getPluginConfig as jest.Mock).mockResolvedValue({
      config: {},
    });
  });

  it.each([
    ["stripe_connect=success", "success", "config.stripe.oauthConnectSuccess"],
    ["stripe_connect=error&reason=denied", "error", "config.stripe.oauthConnectError"],
    ["mp_connect=success", "success", "config.mercadopago.oauthConnectSuccess"],
    ["mp_connect=error&reason=state", "error", "config.mercadopago.oauthConnectError"],
  ] as const)("reports %s without opening the editor", async (query, kind, key) => {
    window.history.replaceState(
      {},
      "",
      `/business/42/dashboard?tab=plugins&${query}`,
    );
    render(<PluginManager businessId="42" />);

    await screen.findByRole("button", { name: "Configure" });
    expect(toast[kind]).toHaveBeenCalledTimes(1);
    expect(toast[kind]).toHaveBeenCalledWith(expect.stringContaining(key));
    expect(window.location.search).toBe("?tab=plugins");
  });

  it("closes the editor and reloads after a disconnect, even with edits", async () => {
    render(<PluginManager businessId="42" />);
    fireEvent.click(await screen.findByRole("button", { name: "Configure" }));
    fireEvent.click(await screen.findByText("edit"));
    const loads = (pluginAPI.business.getBusinessPlugins as jest.Mock).mock
      .calls.length;

    fireEvent.click(screen.getByText("disconnected"));

    await waitFor(() => {
      expect(screen.queryByTestId("plugin-config-modal")).toBeNull();
      expect(pluginAPI.business.getBusinessPlugins).toHaveBeenCalledTimes(
        loads + 1,
      );
    });
  });
});
