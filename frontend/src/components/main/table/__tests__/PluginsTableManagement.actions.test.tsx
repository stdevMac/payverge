/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { PluginsTableManagement } from "../PluginsTableManagement";
import { pluginAPI } from "@/api/plugins";

jest.mock("@/api/plugins", () => ({
  pluginAPI: {
    admin: {
      getAllPlugins: jest.fn(),
      createPlugin: jest.fn(),
      updatePlugin: jest.fn(),
      togglePluginActive: jest.fn(),
      deletePlugin: jest.fn(),
    },
  },
}));
jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key.replace(/^pluginsManagement\./, ""),
}));

const admin = pluginAPI.admin as unknown as Record<string, jest.Mock>;
const plugin = {
  id: 1,
  name: "stripe",
  display_name: "Stripe",
  description: "Cards",
  message: "Cards",
  image: "",
  coming_soon: false,
  category: "payment",
  version: "1.0.0",
  features: "[]",
  config_schema: "{}",
  is_active: true,
};

beforeEach(() => {
  jest.clearAllMocks();
  admin.getAllPlugins.mockResolvedValue({ plugins: [plugin] });
});

describe("PluginsTableManagement actions", () => {
  it("shows a failed load with a retry instead of an empty table", async () => {
    admin.getAllPlugins.mockRejectedValueOnce(new Error("offline"));
    render(<PluginsTableManagement />);
    expect(await screen.findByRole("alert")).toHaveTextContent("loadError");
    expect(screen.queryByText("noPluginsFound")).not.toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "actions.retry" }));
    expect(await screen.findByText("Stripe")).toBeInTheDocument();
  });

  it("opens Add empty after an edit was cancelled", async () => {
    render(<PluginsTableManagement />);
    fireEvent.click(await screen.findByRole("button", { name: "actions.edit" }));
    expect(await screen.findByLabelText("form.pluginName")).toHaveValue("stripe");
    fireEvent.click(screen.getByRole("button", { name: "actions.cancel" }));
    await waitFor(() =>
      expect(screen.queryByText("editModal.title")).not.toBeInTheDocument(),
    );
    fireEvent.click(screen.getByRole("button", { name: "addNewPlugin" }));
    expect(await screen.findByLabelText("form.pluginName")).toHaveValue("");
  });

  it("sends one toggle for a double click", async () => {
    admin.togglePluginActive.mockReturnValue(new Promise(() => undefined));
    render(<PluginsTableManagement />);
    const toggle = await screen.findByRole("button", {
      name: "actions.deactivate",
    });
    fireEvent.click(toggle);
    fireEvent.click(toggle);
    expect(admin.togglePluginActive).toHaveBeenCalledTimes(1);
  });
});
