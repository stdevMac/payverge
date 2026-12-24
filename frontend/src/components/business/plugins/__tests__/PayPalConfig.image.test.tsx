/** @jest-environment jsdom */

import React from "react";
import { fireEvent, render, screen } from "@testing-library/react";

jest.mock("@/i18n/SimpleTranslationProvider", () => ({
  useSimpleLocale: () => ({ locale: "en", setLocale: jest.fn() }),
  getTranslation: (key: string) => key,
}));

jest.mock("next/image", () => ({
  __esModule: true,
  default: (props: Record<string, unknown>) => {
    // eslint-disable-next-line @next/next/no-img-element, jsx-a11y/alt-text
    return <img {...(props as React.ImgHTMLAttributes<HTMLImageElement>)} />;
  },
}));

import PayPalConfig from "../PayPalConfig";

const basePlugin = {
  id: 2,
  name: "paypal",
  display_name: "PayPal",
  description: "PayPal payments",
  image: "",
  category: "payments",
  version: "1.0.0",
  features: "",
  is_enabled: false,
  config: "{}",
};

describe("PayPalConfig logo fallback", () => {
  it("uses the shipped paypal logo when plugin.image is empty", () => {
    render(
      <PayPalConfig
        plugin={basePlugin}
        config={{}}
        onConfigChange={jest.fn()}
        onSave={jest.fn()}
        onCancel={jest.fn()}
      />,
    );

    expect(screen.getByRole("img", { name: "PayPal" })).toHaveAttribute(
      "src",
      expect.stringContaining("paypal-logo.png"),
    );
  });
});

describe("PayPalConfig fields", () => {
  it("saves without callback URLs, which PayPal checkout never used", () => {
    const onSave = jest.fn();
    render(
      <PayPalConfig
        plugin={basePlugin}
        config={{
          client_id: "client-id-12345678901234567890",
          client_secret: "client-secret-12345678901234567890",
          webhook_id: "WH123456789",
          environment: "sandbox",
        }}
        onConfigChange={jest.fn()}
        onSave={onSave}
        onCancel={jest.fn()}
      />,
    );

    expect(screen.queryByText(/baseUrl$/)).toBeNull();
    expect(screen.queryByText(/paymentUrls$/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: /\.save$/ }));
    expect(onSave).toHaveBeenCalledTimes(1);
  });
});

describe("PayPalConfig environment", () => {
  function firstChange(config: Record<string, unknown>) {
    const onConfigChange = jest.fn();
    render(
      <PayPalConfig
        plugin={basePlugin}
        config={config}
        onConfigChange={onConfigChange}
        onSave={jest.fn()}
        onCancel={jest.fn()}
      />,
    );
    fireEvent.change(screen.getByPlaceholderText(/clientIdPlaceholder$/), {
      target: { value: "client-1" },
    });
    return onConfigChange.mock.calls[0][0].environment;
  }

  it("starts a new connection on live, which production servers require", () => {
    expect(firstChange({})).toBe("live");
  });

  it("keeps a saved sandbox environment", () => {
    expect(firstChange({ environment: "sandbox" })).toBe("sandbox");
  });
});
