/** @jest-environment jsdom */

import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";

import PluginManager from "@/components/business/PluginManager";
import { pluginAPI } from "@/api/plugins";
import { setInstanceForTests } from "@/hooks/useInstance";
import { parseInstanceInfo } from "@/lib/instance/instanceInfo";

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
      getTranslatedContent: (plugin: any, field: string) => plugin[field],
      getTranslatedFeatures: () => [],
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
jest.mock("@/components/business/plugins/PluginConfigFactory", () => {
  const Daily = jest.requireActual(
    "@/components/business/plugins/DailyReportConfig",
  ).default;
  const Weekly = jest.requireActual(
    "@/components/business/plugins/WeeklyReportConfig",
  ).default;
  return {
    __esModule: true,
    default: (props: any) =>
      props.plugin.name === "weekly_email_report" ? (
        <Weekly {...props} />
      ) : (
        <Daily {...props} />
      ),
  };
});
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key.split(".").pop(),
}));
jest.mock("next/image", () => ({ __esModule: true, default: () => null }));
jest.mock("react-hot-toast", () => ({ success: jest.fn(), error: jest.fn() }));
jest.mock("@nextui-org/react", () => {
  const React = jest.requireActual("react");
  const Box = ({ children }: any) => <div>{children}</div>;
  return {
    Image: () => null,
    Tooltip: ({ children }: any) => <>{children}</>,
    Modal: ({ children, isOpen }: any) =>
      isOpen ? <div>{children}</div> : null,
    ModalContent: Box,
    ModalHeader: Box,
    ModalBody: Box,
    Card: Box,
    CardBody: Box,
    Switch: () => null,
    // NextUI sends an empty choice when the chosen option is picked again.
    Select: ({
      children,
      selectedKeys,
      onChange,
      ...rest
    }: any) => (
      <select
        aria-label={rest["aria-label"]}
        value={selectedKeys[0]}
        onChange={onChange}
      >
        <option value="">none</option>
        {children}
      </select>
    ),
    SelectItem: ({ children, value }: any) => (
      <option value={value}>{children}</option>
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

function mockReportPlugin(name: string, isEnabled: boolean, config = {}) {
  (pluginAPI.protected.getAllPlugins as jest.Mock).mockResolvedValue({
    plugins: [
      {
        id: 7,
        name,
        display_name: "Report",
        description: "",
        image: "",
        price: "0",
        is_active: true,
        category: "reporting",
        version: "1.0.0",
        features: "[]",
        config_schema: "{}",
      },
    ],
  });
  (pluginAPI.business.getBusinessPlugins as jest.Mock).mockResolvedValue({
    plugins: isEnabled ? [{ plugin_id: 7, is_enabled: true, config: "{}" }] : [],
  });
  (pluginAPI.business.getPluginConfig as jest.Mock).mockResolvedValue({
    config,
  });
}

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

describe("saving a report plugin", () => {
  beforeEach(() => jest.clearAllMocks());

  it("sends the values on screen when the report is turned on", async () => {
    mockReportPlugin("daily_email_report", false);
    render(<PluginManager businessId="42" />);
    fireEvent.click(await screen.findByRole("button", { name: /enable/i }));
    fireEvent.change(await screen.findByLabelText("timeOfDay"), {
      target: { value: "6" },
    });
    fireEvent.click(screen.getByText("saveConfiguration"));
    await waitFor(() =>
      expect(pluginAPI.business.enablePlugin).toHaveBeenCalledWith("42", 7, {
        config: { enabled: true, hour: 6, timezone: "UTC" },
      }),
    );
  });

  it("shows Sunday and midnight as saved, and sends a change on the first click", async () => {
    mockReportPlugin("weekly_email_report", true, {
      enabled: true,
      day_of_week: 0,
      hour: 0,
      timezone: "Europe/Madrid",
    });
    render(<PluginManager businessId="42" />);
    fireEvent.click(await screen.findByRole("button", { name: /configure/i }));
    expect(await screen.findByLabelText("dayOfWeek")).toHaveValue("0");
    const hour = screen.getByLabelText("timeOfDay");
    expect(hour).toHaveValue("0");
    for (const select of screen.getAllByRole("combobox")) {
      const shown = (select as HTMLSelectElement).value;
      expect(shown).not.toBe("");
      fireEvent.change(select, { target: { value: "" } });
      expect(select).toHaveValue(shown);
    }
    fireEvent.change(hour, { target: { value: "5" } });
    fireEvent.click(screen.getByText("saveConfiguration"));
    await waitFor(() =>
      expect(pluginAPI.business.updatePluginConfig).toHaveBeenCalledWith(
        "42",
        7,
        {
          config: {
            enabled: true,
            day_of_week: 0,
            hour: 5,
            timezone: "Europe/Madrid",
          },
        },
      ),
    );
  });
});
