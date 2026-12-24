/** @jest-environment jsdom */
/**
 * Setting up a card provider by hand: the address to register, what is still
 * missing, and no Connect button that could only fail. Uses the real NextUI
 * components, so focus lands on real inputs.
 */
import React from "react";
import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import toast from "react-hot-toast";

import StripeConfig from "../StripeConfig";
import PayPalConfig from "../PayPalConfig";
import MercadoPagoConfig from "../MercadoPagoConfig";
import { ProviderFormFooter } from "../ProviderSetup";
import { businessPluginAPI } from "@/api/plugins";

jest.mock("@/api/plugins", () => ({
  businessPluginAPI: {
    startStripeOAuth: jest.fn(),
    startMercadoPagoOAuth: jest.fn(),
    disablePlugin: jest.fn(),
    testPluginConnection: jest.fn(),
  },
}));

jest.mock("react-hot-toast", () => ({
  __esModule: true,
  default: { success: jest.fn(), error: jest.fn() },
}));

jest.mock("@/config/publicConfig", () => ({
  ...jest.requireActual("@/config/publicConfig"),
  getPublicConfig: () => ({
    apiUrl: "/api/v1",
    publicUrl: "https://eat.example.com",
  }),
}));

jest.mock("next/image", () => ({
  __esModule: true,
  // eslint-disable-next-line @next/next/no-img-element
  default: (props: { alt?: string }) => <img alt={props.alt ?? ""} />,
}));

const plugin = {
  id: 3,
  name: "stripe",
  display_name: "Stripe",
  description: "",
  image: "",
  category: "payment",
  version: "1.0.0",
  features: "[]",
  is_enabled: false,
  config: "{}",
};

const notConfigured = { response: { status: 503 } };

function setup(
  Component: React.ComponentType<any>,
  props: Record<string, unknown> = {},
) {
  const onSave = jest.fn();
  const onConfigChange = jest.fn();
  render(
    <Component
      plugin={plugin}
      config={{}}
      onConfigChange={onConfigChange}
      onSave={onSave}
      onCancel={jest.fn()}
      businessId="42"
      {...props}
    />,
  );
  return { onSave, onConfigChange };
}

const save = () => screen.getByRole("button", { name: "Save" });
const type = (label: string | RegExp, value: string) =>
  fireEvent.change(screen.getByLabelText(label), { target: { value } });

beforeEach(() => jest.clearAllMocks());

describe("one-click connect", () => {
  it.each([
    ["Stripe", StripeConfig, /Connect with Stripe/, "Secret key"],
    ["Mercado Pago", MercadoPagoConfig, /Connect with Mercado Pago/, "Access token"],
  ] as const)(
    "%s: no Connect button and the key form open when the server has no app",
    (_name, Component, button, field) => {
      setup(Component, { connectAvailable: false });
      expect(screen.queryByRole("button", { name: button })).toBeNull();
      expect(
        screen.getByText(/One-click connect isn't set up on this server/),
      ).toBeInTheDocument();
      expect(
        screen.getByLabelText(new RegExp(`^${field}`)),
      ).toBeInTheDocument();
    },
  );

  it.each([
    ["Stripe", StripeConfig, /Connect with Stripe/, "startStripeOAuth"],
    ["Mercado Pago", MercadoPagoConfig, /Connect with Mercado Pago/, "startMercadoPagoOAuth"],
  ] as const)(
    "%s: a 503 turns into the same sentence, without a toast",
    async (_name, Component, button, call) => {
      (businessPluginAPI[call] as jest.Mock).mockRejectedValue(notConfigured);
      setup(Component);
      await act(async () => {
        fireEvent.click(screen.getByRole("button", { name: button }));
      });
      await waitFor(() =>
        expect(screen.queryByRole("button", { name: button })).toBeNull(),
      );
      expect(
        screen.getByText(/One-click connect isn't set up on this server/),
      ).toBeInTheDocument();
      expect(toast.error).not.toHaveBeenCalled();
    },
  );

  it("keeps the retry message for any other failure", async () => {
    (businessPluginAPI.startStripeOAuth as jest.Mock).mockRejectedValue({
      response: { status: 500 },
    });
    setup(StripeConfig);
    await act(async () => {
      fireEvent.click(
        screen.getByRole("button", { name: /Connect with Stripe/ }),
      );
    });
    expect(toast.error).toHaveBeenCalledTimes(1);
    expect(
      screen.getByRole("button", { name: /Connect with Stripe/ }),
    ).toBeInTheDocument();
  });
});

describe("webhook address", () => {
  it.each([
    ["stripe", StripeConfig, "charge.dispute.created"],
    ["paypal", PayPalConfig, "Customer dispute created"],
  ] as const)("%s: shows this site's address and the events", (id, Component, event) => {
    setup(Component, { connectAvailable: false });
    expect(screen.getByTestId(`${id}-webhook-url`)).toHaveTextContent(
      `https://eat.example.com/api/v1/webhooks/${id}`,
    );
    expect(screen.getByText(event)).toBeInTheDocument();
  });

  it("copies the address, and says so when the browser refuses", async () => {
    const writeText = jest.fn().mockResolvedValue(undefined);
    Object.assign(navigator, { clipboard: { writeText } });
    setup(PayPalConfig);
    const copy = screen.getByRole("button", { name: "Copy the webhook address" });
    await act(async () => {
      fireEvent.click(copy);
    });
    expect(writeText).toHaveBeenCalledWith(
      "https://eat.example.com/api/v1/webhooks/paypal",
    );
    expect(toast.success).toHaveBeenCalledTimes(1);

    writeText.mockRejectedValue(new Error("denied"));
    await act(async () => {
      fireEvent.click(copy);
    });
    expect(toast.error).toHaveBeenCalledTimes(1);
  });
});

describe("what is still missing", () => {
  it("PayPal: names the webhook ID beside Save and goes to it", () => {
    const { onSave } = setup(PayPalConfig, {
      config: {
        client_id: "client-id-12345678901234567890",
        client_secret: "client-secret-12345678901234567890",
      },
    });
    expect(screen.getByTestId("provider-form-blockers")).toHaveTextContent(
      "Missing: Webhook ID",
    );
    fireEvent.click(screen.getByRole("button", { name: "Webhook ID" }));
    expect(screen.getByLabelText(/^Webhook ID/)).toHaveFocus();

    (document.activeElement as HTMLElement).blur();
    fireEvent.click(save());
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByLabelText(/^Webhook ID/)).toHaveFocus();
  });

  it("PayPal: the credential fields take focus too", () => {
    setup(PayPalConfig);
    fireEvent.click(save());
    expect(screen.getByLabelText("Client ID")).toHaveFocus();
  });

  it("Mercado Pago: opens the collapsed keys and focuses the field", async () => {
    setup(MercadoPagoConfig);
    // Connect is the way in, so an untouched form asks for nothing.
    expect(screen.getByTestId("provider-form-blockers")).toBeEmptyDOMElement();
    fireEvent.click(save());
    await waitFor(() =>
      expect(screen.getByLabelText("Access token")).toHaveFocus(),
    );
    expect(screen.getByTestId("provider-form-blockers")).toHaveTextContent(
      "Missing: Access token, Public key, Webhook secret",
    );
  });

  it("saves once nothing is missing", () => {
    const { onSave } = setup(StripeConfig, {
      connectAvailable: false,
      config: { secret_key: "rk_live_x", publishable_key: "pk_live_x" },
    });
    expect(screen.getByTestId("provider-form-blockers")).toBeEmptyDOMElement();
    fireEvent.click(save());
    expect(onSave).toHaveBeenCalledTimes(1);
  });
});

describe("Stripe keys in the wrong box", () => {
  it("recognises a publishable key pasted as the secret key", () => {
    setup(StripeConfig, { connectAvailable: false });
    type(/^Secret key/, "pk_test_123");
    expect(
      screen.getByText(
        "This looks like your publishable key. The secret key starts with sk_ or rk_.",
      ),
    ).toBeInTheDocument();
    expect(screen.getByTestId("provider-form-blockers")).toHaveTextContent(
      "Check: Secret key",
    );
  });

  it("recognises a secret key pasted as the publishable key", () => {
    const { onSave } = setup(StripeConfig, { connectAvailable: false });
    type(/^Publishable key/, "sk_test_123");
    expect(
      screen.getByText(/This looks like your secret key/),
    ).toBeInTheDocument();
    fireEvent.click(save());
    expect(onSave).not.toHaveBeenCalled();
  });

  it("says what a key should look like otherwise", () => {
    setup(StripeConfig, { connectAvailable: false });
    type(/^Secret key/, "hello");
    expect(
      screen.getByText("The secret key starts with sk_ or rk_."),
    ).toBeInTheDocument();
  });
});

describe("Mercado Pago country", () => {
  it("starts on the venue's country and this server's address", () => {
    const { onConfigChange } = setup(MercadoPagoConfig, {
      connectAvailable: false,
      businessCountry: "MX",
    });
    type("Public key", "APP_USR-1");
    expect(onConfigChange).toHaveBeenLastCalledWith(
      expect.objectContaining({
        country: "MX",
        base_url: "https://eat.example.com",
      }),
    );
    expect(screen.queryByRole("note")).toBeNull();
  });

  it("understands a country typed as a name", () => {
    const { onConfigChange } = setup(MercadoPagoConfig, {
      connectAvailable: false,
      businessCountry: "México",
    });
    expect(screen.queryByRole("note")).toBeNull();
    type("Public key", "APP_USR-1");
    expect(onConfigChange).toHaveBeenLastCalledWith(
      expect.objectContaining({ country: "MX" }),
    );
  });

  it("lets the server address be emptied", () => {
    function Editor() {
      const [config, setConfig] = React.useState<Record<string, any>>({});
      return (
        <MercadoPagoConfig
          plugin={plugin as any}
          config={config}
          onConfigChange={setConfig}
          onSave={jest.fn()}
          onCancel={jest.fn()}
          businessId="42"
          connectAvailable={false}
        />
      );
    }
    render(<Editor />);
    const address = screen.getByDisplayValue("https://eat.example.com");
    fireEvent.change(address, { target: { value: "" } });
    expect(address).toHaveValue("");
  });

  it("says when Mercado Pago does not serve the venue's country", () => {
    setup(MercadoPagoConfig, { businessCountry: "US" });
    expect(screen.getByRole("note")).toHaveTextContent(/Mercado Pago only works in/);
  });
});

describe("Enter", () => {
  it.each([
    ["Stripe", StripeConfig, /^Secret key/],
    ["PayPal", PayPalConfig, /^Client ID/i],
    ["Mercado Pago", MercadoPagoConfig, /^Access token/],
  ] as const)("%s: acts like Save", async (_name, Component, label) => {
    const { onSave } = setup(Component, { connectAvailable: false });
    const field = screen.getByLabelText(label);
    const form = field.closest("form");
    expect(form).not.toBeNull();
    // Nothing else in the form may take the key press.
    expect(form?.querySelectorAll('[type="submit"], button:not([type])')).toHaveLength(1);
    await userEvent.type(field, "{Enter}");
    // Still incomplete: Save names what is missing instead of saving.
    expect(onSave).not.toHaveBeenCalled();
    expect(screen.getByTestId("provider-form-blockers")).not.toBeEmptyDOMElement();
  });

  it("saves a complete form once", async () => {
    const onSave = jest.fn();
    render(
      <form onSubmit={(event) => event.preventDefault()}>
        <input aria-label="Key" />
        <ProviderFormFooter blockers={[]} onSave={onSave} onCancel={jest.fn()} />
      </form>,
    );
    await userEvent.type(screen.getByLabelText("Key"), "{Enter}");
    expect(onSave).toHaveBeenCalledTimes(1);
  });
});
