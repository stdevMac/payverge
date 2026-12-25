/** @jest-environment jsdom */

import React, { useEffect } from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";

import PluginManager from "@/components/business/PluginManager";
import { pluginAPI } from "@/api/plugins";
import { setInstanceForTests } from "@/hooks/useInstance";
import { parseInstanceInfo } from "@/lib/instance/instanceInfo";

jest.mock("@/api/plugins", () => ({
  pluginAPI: {
    protected: { getAllPlugins: jest.fn() },
    business: { getBusinessPlugins: jest.fn(), getPluginConfig: jest.fn() },
    utils: {
      getTranslatedContent: (plugin: any, field: string) => plugin[field],
      getTranslatedFeatures: () => [],
    },
  },
}));
jest.mock("@/hooks/useBusinessAccess", () => ({
  useBusinessAccess: () => ({ hasAccess: true, loading: false }),
}));
jest.mock("@/api/business", () => ({
  businessApi: { getBusiness: jest.fn().mockResolvedValue({ id: 42 }) },
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));
jest.mock("next/navigation", () => ({
  useSearchParams: () => new URLSearchParams(),
}));

// Like the Telegram and Trustpilot panels: fills in a default when it opens.
function MockPanel({ config, onConfigChange }: any) {
  useEffect(() => {
    onConfigChange({ business_name: "", ...config });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);
  return (
    <input
      aria-label="key"
      value={config.secret_key ?? ""}
      onChange={(e) => onConfigChange({ ...config, secret_key: e.target.value })}
    />
  );
}
jest.mock("@/components/business/plugins/PluginConfigFactory", () => ({
  __esModule: true,
  default: (props: any) => <MockPanel {...props} />,
}));

const question = /unsaved plugin configuration|discardConfig\.description/;

async function openPanel() {
  render(<PluginManager businessId="42" />);
  fireEvent.click(await screen.findByRole("button", { name: /configure/i }));
  return screen.findByLabelText("key");
}

async function back() {
  await act(async () => {
    window.dispatchEvent(new PopStateEvent("popstate"));
  });
}

describe("Back in the settings of a plugin", () => {
  beforeAll(() => setInstanceForTests(parseInstanceInfo({ features: {} })));
  beforeEach(() => {
    (pluginAPI.protected.getAllPlugins as jest.Mock).mockResolvedValue({
      plugins: [
        { id: 7, name: "stripe", display_name: "Stripe", description: "", image: "", price: "0", is_active: true, category: "payment", version: "1", features: "[]" },
      ],
    });
    (pluginAPI.business.getBusinessPlugins as jest.Mock).mockResolvedValue({
      plugins: [{ plugin_id: 7, is_enabled: true, config: "{}" }],
    });
    (pluginAPI.business.getPluginConfig as jest.Mock).mockResolvedValue({ config: {} });
  });

  it("closes an untouched dialog without a question", async () => {
    await openPanel();
    await back();
    expect(screen.queryByText(question)).toBeNull();
    await waitFor(() => expect(screen.queryByLabelText("key")).toBeNull());
  });

  it("asks before a typed key is lost, and keeps it", async () => {
    const field = await openPanel();
    fireEvent.change(field, { target: { value: "sk_test_typed" } });
    await back();
    expect(await screen.findByText(question)).toBeInTheDocument();
    expect(field).toHaveValue("sk_test_typed");
    // Back once more does not throw it away either.
    await back();
    expect(field).toHaveValue("sk_test_typed");
  });
});
