/** @jest-environment jsdom */
import React from "react";
import { act, render } from "@testing-library/react";
import PaymentSection from "@/components/guest/PaymentSection";
import { paymentPluginAPI } from "@/api/plugins";
import { parseInstanceInfo } from "@/lib/instance/instanceInfo";
import {
  resetInstanceCacheForTests,
  setInstanceForTests,
} from "@/hooks/useInstance";

jest.mock("next/dynamic", () => ({
  __esModule: true,
  default: () => () => null,
}));

jest.mock("@/api/plugins", () => ({
  paymentPluginAPI: {
    getBusinessPaymentPlugins: jest.fn(),
    createPluginPayment: jest.fn(),
    getPluginPaymentStatus: jest.fn(),
  },
}));

// `t` must keep its identity, as the real one does: a new one per render would
// reload the payment methods by itself and hide the bug.
jest.mock("@/i18n/GuestTranslationProvider", () => {
  const translation = { t: (key: string) => key, currentLanguage: "en" };
  return { useGuestTranslation: () => translation };
});

jest.mock("@/components/common/CurrencyConverter", () => ({
  CurrencyPrice: ({ amount }: { amount: number }) => <span>{amount}</span>,
}));

jest.mock("@/components/payment/PaymentProcessor", () => ({
  __esModule: true,
  default: () => null,
}));
jest.mock("@/components/payment/CrossChainPayment", () => ({
  __esModule: true,
  default: () => null,
}));
jest.mock("@/components/payment/PaymentStatusChecker", () => ({
  __esModule: true,
  default: () => null,
}));

const WALLET = "0x1111111111111111111111111111111111111111";
const usdc = { name: "usdc_payment", display_name: "USDC", is_enabled: true, is_available: true, enabled: true };

const reported = async (
  plugins: unknown[],
  businessAddress: string,
  crypto = true,
) => {
  setInstanceForTests(
    parseInstanceInfo({
      product_name: "Payverge",
      registration_mode: "invite",
      features: { crypto },
    }),
  );
  (paymentPluginAPI.getBusinessPaymentPlugins as jest.Mock).mockResolvedValue({
    plugins,
    counter_settlement_ready: true,
  });
  const onUSDCOfferedChange = jest.fn();
  render(
    <PaymentSection
      billId={1}
      billToken="tok"
      businessId={1}
      amount={20}
      businessName="Cafe"
      businessAddress={businessAddress}
      tipAddress=""
      tableCode="T1"
      onPaymentComplete={jest.fn()}
      onUSDCOfferedChange={onUSDCOfferedChange}
    />,
  );
  await act(async () => {});
  return onUSDCOfferedChange.mock.lastCall?.[0];
};

afterEach(() => resetInstanceCacheForTests());

it("offers USDC with the plugin on and a wallet to receive it", async () => {
  expect(await reported([usdc], WALLET)).toBe(true);
});

it("does not without a wallet, without the plugin, or with crypto off", async () => {
  expect(await reported([usdc], "")).toBe(false);
  expect(await reported([], WALLET)).toBe(false);
  expect(await reported([usdc], WALLET, false)).toBe(false);
});
