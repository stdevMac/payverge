/** @jest-environment jsdom */
import React from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import TrustpilotConfig from "./TrustpilotConfig";

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en" }),
  getTranslation: (key: string) => key,
}));

jest.mock("next/image", () => ({
  __esModule: true,
  default: (props: { alt?: string; src?: string }) => (
    // eslint-disable-next-line @next/next/no-img-element
    <img alt={props.alt || ""} src={props.src} />
  ),
}));

const plugin = {
  id: 1,
  name: "trustpilot",
  display_name: "Trustpilot",
  description: "Reviews",
  image: "/images/plugins/trustpilot.png",
  category: "marketing",
  version: "1.0",
  features: "",
  is_enabled: false,
  config: "{}",
};

describe("TrustpilotConfig connected panel", () => {
  it("takes its status and button text from the translations", () => {
    render(
      <TrustpilotConfig
        plugin={plugin}
        config={{ business_name: "Cafe", trustpilot_url: "https://example.com" }}
        onConfigChange={jest.fn()}
        onSave={jest.fn()}
        onCancel={jest.fn()}
      />,
    );

    const prefix =
      "businessDashboard.dashboard.pluginManager.config.trustpilot.";
    for (const key of ["connectedTitle", "active", "reconfigure"]) {
      expect(screen.getByText(prefix + key)).toBeInTheDocument();
    }
  });
});

describe("TrustpilotConfig required-field validation (L6-30)", () => {
  it("disables save and does not call onSave when required fields are empty", () => {
    const onSave = jest.fn();
    render(
      <TrustpilotConfig
        plugin={plugin}
        config={{}}
        onConfigChange={jest.fn()}
        onSave={onSave}
        onCancel={jest.fn()}
      />,
    );

    const saveBtn = screen.getByRole("button", {
      name: "businessDashboard.dashboard.pluginManager.config.save",
    });
    expect(saveBtn).toBeDisabled();
    fireEvent.click(saveBtn);
    expect(onSave).not.toHaveBeenCalled();
  });

  it("calls onSave when business name and URL are filled", () => {
    const onSave = jest.fn();
    render(
      <TrustpilotConfig
        plugin={plugin}
        config={{}}
        onConfigChange={jest.fn()}
        onSave={onSave}
        onCancel={jest.fn()}
      />,
    );

    const inputs = screen.getAllByRole("textbox");
    fireEvent.change(inputs[0], { target: { value: "Cafe Test" } });
    fireEvent.change(inputs[1], {
      target: { value: "https://www.trustpilot.com/review/example.com" },
    });

    const saveBtn = screen.getByRole("button", {
      name: "businessDashboard.dashboard.pluginManager.config.save",
    });
    expect(saveBtn).not.toBeDisabled();
    fireEvent.click(saveBtn);
    expect(onSave).toHaveBeenCalledTimes(1);
  });

  it.each([
    [false, false],
    [true, true],
  ])("after a save that returns %s, connected is %s", async (saved, connected) => {
    let finish: (ok: boolean) => void = () => {};
    const onSave = jest.fn(
      () => new Promise<boolean>((resolve) => (finish = resolve)),
    );
    render(
      <TrustpilotConfig
        plugin={{ ...plugin, image: "" }}
        config={{}}
        onConfigChange={jest.fn()}
        onSave={onSave}
        onCancel={jest.fn()}
      />,
    );
    expect(screen.getByAltText("Trustpilot")).toHaveAttribute(
      "src",
      "/images/plugins/trustpilot-logo.png",
    );
    const inputs = screen.getAllByRole("textbox");
    fireEvent.change(inputs[0], { target: { value: "Cafe Test" } });
    fireEvent.change(inputs[1], { target: { value: "https://example.com" } });
    const save = screen.getByRole("button", {
      name: "businessDashboard.dashboard.pluginManager.config.save",
    });
    fireEvent.click(save);
    expect(save).toBeDisabled();
    fireEvent.click(save);
    expect(onSave).toHaveBeenCalledTimes(1);
    expect(screen.queryByText("businessDashboard.dashboard.pluginManager.config.trustpilot.connectedTitle")).toBeNull();

    finish(saved);
    if (connected) {
      expect(
        await screen.findByText("businessDashboard.dashboard.pluginManager.config.trustpilot.connectedTitle"),
      ).toBeInTheDocument();
    } else {
      await waitFor(() => expect(save).toBeEnabled());
      expect(screen.queryByText("businessDashboard.dashboard.pluginManager.config.trustpilot.connectedTitle")).toBeNull();
      expect(inputs[0]).toHaveValue("Cafe Test");
    }
  });
});
