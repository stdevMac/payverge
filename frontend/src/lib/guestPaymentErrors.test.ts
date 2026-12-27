import fs from "fs";
import path from "path";

import {
  guestPaymentErrorInfo,
  presentGuestPaymentError,
  presentSplitHoldError,
} from "./guestPaymentErrors";

const guestMessagesDir = path.resolve(__dirname, "../i18n/guest-messages");

function guestMessage(locale: string, key: string): unknown {
  const messages = JSON.parse(
    fs.readFileSync(path.join(guestMessagesDir, `${locale}.json`), "utf8"),
  ) as Record<string, unknown>;
  return key
    .split(".")
    .reduce<unknown>(
      (node, part) =>
        node && typeof node === "object"
          ? (node as Record<string, unknown>)[part]
          : undefined,
      messages,
    );
}

describe("presentGuestPaymentError", () => {
  it("sends a transfer under review to staff, in every guest language", () => {
    const { messageKey } = presentGuestPaymentError({
      code: "crypto_transfer_review",
      isNetwork: false,
    });
    expect(messageKey).toBe("paymentProcessor.transferNeedsStaffBody");
    const locales = fs
      .readdirSync(guestMessagesDir)
      .filter((file) => /^[^.]+\.json$/.test(file))
      .map((file) => file.replace(".json", ""));
    expect(
      locales.filter((l) => typeof guestMessage(l, messageKey) !== "string"),
    ).toEqual([]);
  });

  it("maps awaiting_confirmations to guest key", () => {
    const p = presentGuestPaymentError({
      code: "awaiting_confirmations",
      isNetwork: false,
    });
    expect(p.messageKey).toBe("payment.errors.awaitingConfirmations");
  });

  it("maps verification_unavailable to guest key", () => {
    const p = presentGuestPaymentError({
      code: "verification_unavailable",
      isNetwork: false,
    });
    expect(p.messageKey).toBe("payment.errors.verificationUnavailable");
    expect(p.preserveCart).toBe(true);
  });

  it("maps split_share_conflict to guest key", () => {
    const p = presentGuestPaymentError({
      code: "split_share_conflict",
      isNetwork: false,
    });
    expect(p.messageKey).toBe("payment.errors.splitShareConflict");
  });

  it("maps an admin-locked venue to the localized ordering-disabled message", () => {
    const p = presentGuestPaymentError({
      code: "business_unavailable",
      isNetwork: false,
    });
    expect(p.messageKey).toBe("menu.orderingDisabled");
  });

  it("network failure uses generic key", () => {
    const p = presentGuestPaymentError({ isNetwork: true });
    expect(p.messageKey).toBe("payment.errors.generic");
  });

  it("unknown code uses generic, never raw message", () => {
    const p = presentGuestPaymentError({
      code: "SOME_NEW_CODE",
      message: "Table split failed",
      isNetwork: false,
    });
    expect(p.messageKey).toBe("payment.errors.generic");
  });

  it("maps cashier request failure codes to specific keys", () => {
    expect(
      presentGuestPaymentError({
        code: "payment_request_failed",
        isNetwork: false,
      }).messageKey,
    ).toBe("payment.errors.cashierRequestFailed");
    expect(
      presentGuestPaymentError({
        code: "bill_not_payable",
        isNetwork: false,
      }).messageKey,
    ).toBe("payment.errors.billNotPayable");
    expect(
      presentGuestPaymentError({
        code: "idempotency_conflict",
        isNetwork: false,
      }).messageKey,
    ).toBe("payment.errors.idempotencyConflict");
    expect(
      presentGuestPaymentError({
        code: "CONFLICT",
        isNetwork: false,
      }).messageKey,
    ).toBe("payment.errors.billNotPayable");
    expect(
      presentGuestPaymentError({
        code: "payment_request_pending",
        isNetwork: false,
      }).messageKey,
    ).toBe("bill.cashierRequestSentNote");
  });
});

describe("presentGuestPaymentError USDC payer binding", () => {
  const cases: Record<string, string> = {
    amount_mismatch: "payment.errors.cryptoTransferNotForQuote",
    transfer_predates_quote: "payment.errors.cryptoTransferNotForQuote",
    crypto_tx_already_recorded: "payment.errors.cryptoTransferNotForQuote",
    crypto_quote_used: "payment.errors.cryptoQuoteUsed",
    crypto_quote_expired: "payment.errors.cryptoQuoteExpired",
    crypto_quote_limit: "payment.errors.generic",
  };

  it.each(Object.entries(cases))("maps %s to %s", (code, key) => {
    const p = presentGuestPaymentError({ code, isNetwork: false });
    expect(p.messageKey).toBe(key);
    expect(p.preserveCart).toBe(true);
  });

  it("ships every payer-binding message in all guest locales", () => {
    const locales = fs
      .readdirSync(guestMessagesDir)
      .filter((file) => file.endsWith(".json") && !file.startsWith("."))
      .map((file) => file.replace(/\.json$/, ""));
    expect(locales).toHaveLength(21);
    const keys = [
      ...new Set(Object.values(cases)),
      "paymentProcessor.exactUsdcAmount",
      "paymentProcessor.exactUsdcHint",
    ];
    for (const locale of locales) {
      for (const key of keys) {
        const value = guestMessage(locale, key);
        expect({
          locale,
          key,
          ok: typeof value === "string" && value.trim() !== "",
        }).toEqual({
          locale,
          key,
          ok: true,
        });
      }
    }
  });
});

describe("presentSplitHoldError", () => {
  it("maps the expired-hold sentinel to a specific message", () => {
    expect(
      presentSplitHoldError({
        code: "split_share_conflict",
        message: "split hold has expired",
        isNetwork: false,
      }).messageKey,
    ).toBe("payment.errors.splitHoldExpired");
  });

  it("maps the over-balance sentinel to a specific message", () => {
    expect(
      presentSplitHoldError({
        code: "split_share_conflict",
        message: "split amount exceeds available balance",
        isNetwork: false,
      }).messageKey,
    ).toBe("payment.errors.splitHoldOverBalance");
  });

  it("maps the item-taken sentinel to a specific message", () => {
    expect(
      presentSplitHoldError({
        code: "split_share_conflict",
        message: "split item fraction is unavailable",
        isNetwork: false,
      }).messageKey,
    ).toBe("payment.errors.splitHoldItemTaken");
  });

  it("keeps the generic conflict message for unknown conflict shapes", () => {
    expect(
      presentSplitHoldError({
        code: "split_share_conflict",
        message: "split share is already finalized",
        isNetwork: false,
      }).messageKey,
    ).toBe("payment.errors.splitShareConflict");
  });

  it("maps split_not_open and falls back generically", () => {
    expect(
      presentSplitHoldError({ code: "split_not_open", isNetwork: false })
        .messageKey,
    ).toBe("payment.errors.splitNotOpen");
    expect(presentSplitHoldError({ isNetwork: true }).messageKey).toBe(
      "bill.splitHoldFailed",
    );
    expect(
      presentSplitHoldError({ code: "weird", isNetwork: false }).messageKey,
    ).toBe("bill.splitHoldFailed");
  });
});

describe("rate limited payment", () => {
  it("is recognised by its status, unless the backend sent a code", () => {
    const status429 = (data: unknown) =>
      guestPaymentErrorInfo({ response: { status: 429, data } }).code;
    expect(status429({ error: "Payment rate limit exceeded." })).toBe(
      "rate_limited",
    );
    expect(status429(undefined)).toBe("rate_limited");
    expect(status429({ code: "crypto_quote_limit" })).toBe("crypto_quote_limit");
    expect(
      guestPaymentErrorInfo({ response: { status: 500, data: {} } }).code,
    ).toBeUndefined();
  });
});

describe("how long somebody else's payment takes", () => {
  const refusal = (params?: Record<string, unknown>) => ({
    response: {
      status: 409,
      data: { code: "online_checkout_in_progress", ...(params && { params }) },
    },
  });
  it.each([
    ["a card checkout", refusal(), "onlineCheckoutInProgress"],
    ["a USDC payment", refusal({ payment: "usdc" }), "usdcPaymentInProgress"],
    ["something newer", refusal({ payment: "x" }), "onlineCheckoutInProgress"],
  ])("tells %s apart", (_what, err, key) => {
    expect(
      presentGuestPaymentError(guestPaymentErrorInfo(err)).messageKey,
    ).toBe(`payment.errors.${key}`);
  });
});

describe("errors that say what to do before retrying", () => {
  it.each([
    ["amount_not_representable", "payment.errors.amountNotRepresentable"],
    ["rate_limited", "payment.errors.rateLimited"],
    ["crypto_payments_paused", "payment.errors.pluginUnavailable"],
    ["online_checkout_in_progress", "payment.errors.onlineCheckoutInProgress"],
    ["usdc_payment_in_progress", "payment.errors.usdcPaymentInProgress"],
  ])("explains %s in every guest language", (code, key) => {
    const { messageKey } = presentGuestPaymentError({ code, isNetwork: false });
    expect(messageKey).toBe(key);

    const locales = fs
      .readdirSync(guestMessagesDir)
      .filter((file) => file.endsWith(".json") && !file.startsWith("."))
      .map((file) => file.replace(".json", ""));
    expect(locales.length).toBeGreaterThanOrEqual(21);
    const missing = locales.filter(
      (locale) => typeof guestMessage(locale, messageKey) !== "string",
    );
    expect(missing).toEqual([]);
  });
});
