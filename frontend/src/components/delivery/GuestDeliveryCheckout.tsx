"use client";

import { getSafeApiErrorMessage } from "@/utils/apiError";
import { AccessibleInput } from "@/components/ui/AccessibleInput";
import { AccessibleTextarea } from "@/components/ui/AccessibleTextarea";

import React, { useState, useRef, useEffect, useCallback } from "react";
import {
  Modal,
  ModalContent,
  ModalHeader,
  ModalBody,
  ModalFooter,
  Button,

  Divider,
  Card,
  CardBody,
  Chip,
} from "@nextui-org/react";
import { ShoppingCart, MapPin, Truck, Clock, AlertCircle, CreditCard, Banknote } from "lucide-react";
import { guestDeliveryApi, type DeliveryQuoteDto } from "@/api/delivery";
import { asDollars, roundDollars } from "@/types/money";
import {
  chargesWholeUnits,
  formatGuestCurrency,
  percentageCharge,
} from "@/utils/guestCurrencyFormatter";
import { amountExampleFor } from "@/lib/currencyUnits";
import { tryParseLocaleDecimal } from "@/lib/parseLocaleDecimal";
import { isSafeExternalTrackingUrl } from "@/lib/externalUrl";
import { deliveryAddressText } from "@/lib/deliveryAddress";
import { deliveryGuestPath } from "@/lib/deliveryLocale";
import type { FulfillmentContext } from "@/hooks/useFulfillmentContext";
import { useRouter } from "next/navigation";
import { useGuestTranslation } from "@/i18n/GuestTranslationProvider";
import { useSuppressCookieBanner } from "@/contexts/CookieConsentContext";

import { BundleChoiceSummary } from "@/components/guest/BundleChoices";
import { cartToCheckoutItems, type CartItem } from "./deliveryCart";
import {
  localizeBackendError,
  localizeQuoteReason,
} from "./deliveryGuestLocalization";
import {
  getOrCreateCheckoutRequestId,
  clearCheckoutRequestId,
  computeCheckoutFingerprint,
} from "./checkoutRequestId";
import { GuestDemoPersonalDataNotice } from "@/components/demo/DemoPersonalDataNotice";

export type { CartItem };

interface GuestDeliveryCheckoutProps {
  isOpen: boolean;
  onClose: () => void;
  businessId: number;
  businessName: string;
  fulfillmentContext: FulfillmentContext;
  cart: CartItem[];
  /** Server prices for this cart (useDeliveryCartQuote); null until known. */
  cartQuote?: DeliveryQuoteDto | null;
  onSuccess?: () => void;
  /** Business default currency (ISO 4217); falls back to USD. */
  currency?: string;
  /** Business tax rate as a percent (e.g. 8 = 8%). Used in the price
   *  breakdown estimate. Matches backend ComputeBillTotals. Defaults to 0 when
   *  not available. */
  taxRate?: number;
  /** Business service fee rate as a percent (e.g. 5 = 5%). Defaults to 0. */
  serviceFeeRate?: number;
}

function cartSubtotal(cart: CartItem[]): number {
  // Whole cents: 3 x 4.10 adds up to 12.299999999999999, which would miss a
  // 12.30 order minimum.
  return roundDollars(
    cart.reduce((sum, item) => {
      const itemTotal =
        (item.unit_price +
          item.options.reduce((s, o) => s + o.price_change, 0)) *
        item.quantity;
      return sum + itemTotal;
    }, 0),
  );
}

const EMAIL_REGEX = /^[^@\s]+@[^@\s]+\.[^@\s]+$/;

type ContactField = "name" | "phone" | "email";

/** The currency's symbol (e.g. "$", "€", "¥") for use as an input prefix. */
function currencySymbol(currencyCode: string): string {
  try {
    const parts = new Intl.NumberFormat(undefined, {
      style: "currency",
      currency: currencyCode,
      currencyDisplay: "narrowSymbol",
    }).formatToParts(0);
    return parts.find((p) => p.type === "currency")?.value || currencyCode;
  } catch (e) {
    console.error("Failed to resolve currency symbol", e);
    return currencyCode;
  }
}

export default function GuestDeliveryCheckout({
  isOpen,
  onClose,
  businessId,
  businessName,
  fulfillmentContext,
  cart,
  cartQuote = null,
  onSuccess,
  currency = "USD",
  taxRate = 0,
  serviceFeeRate = 0,
}: GuestDeliveryCheckoutProps) {
  const router = useRouter();
  const { t, currentLanguage } = useGuestTranslation();
  useSuppressCookieBanner(isOpen);
  const fmtCurrency = (amount: number, code: string) =>
    formatGuestCurrency(amount, code, currentLanguage);
  const [customerName, setCustomerName] = useState("");
  const [customerPhone, setCustomerPhone] = useState("");
  const [customerEmail, setCustomerEmail] = useState("");
  const [driverTip, setDriverTip] = useState("");
  const [notes, setNotes] = useState("");
  const [placing, setPlacing] = useState(false);
  const [error, setError] = useState("");
  const [fieldErrors, setFieldErrors] = useState<Partial<Record<ContactField, string>>>({});
  const nameRef = useRef<HTMLInputElement>(null);
  const phoneRef = useRef<HTMLInputElement>(null);
  const emailRef = useRef<HTMLInputElement>(null);
  // Payment-mode disclosure (DLV-GUEST-5): tell the guest BEFORE they place
  // the order whether they'll pay online after acceptance or cash on delivery.
  // Resolved from the public delivery-settings endpoint; if it can't be
  // resolved we show nothing rather than guessing.
  const [paymentMode, setPaymentMode] = useState<"online" | "cash_on_delivery" | null>(null);
  // Distinguishes "fetch failed" from "still loading" so the disclosure's
  // absence is never silent — the guest gets an inline retry instead. (Wave 5)
  const [settingsFailed, setSettingsFailed] = useState(false);

  const loadPaymentMode = useCallback(async () => {
    if (!businessId) return;
    setSettingsFailed(false);
    try {
      const settings = await guestDeliveryApi.getSettings(businessId);
      const mode = settings?.payment_mode;
      if (mode === "online" || mode === "cash_on_delivery") {
        setPaymentMode(mode);
      }
    } catch {
      setSettingsFailed(true);
    }
  }, [businessId]);

  useEffect(() => {
    if (!isOpen) return;
    void loadPaymentMode();
  }, [isOpen, loadPaymentMode]);

  // The re-quote made when the guest places the order, for the cart it priced.
  const [submitQuote, setSubmitQuote] = useState<{
    cart: CartItem[];
    quote: DeliveryQuoteDto;
  } | null>(null);
  const liveQuote = submitQuote?.cart === cart ? submitQuote.quote : cartQuote;
  // Offers are applied by the server only. Until its prices are in, show the
  // catalog ones; placing the order asks again and stops if the total is higher.
  const pricing = liveQuote?.pricing;
  const subtotal = pricing?.subtotal ?? cartSubtotal(cart);
  const discount = pricing?.discount ?? 0;
  // feeJustChanged: tracks that we showed the fee-changed notice; the NEXT
  // submit should bypass the block and proceed to checkout.
  const feeJustChangedRef = useRef(false);
  const [changeNotice, setChangeNotice] = useState<"fee" | "total" | null>(null);
  const feeChanged = changeNotice === "fee";

  // Apply free_delivery_minimum client-side so the displayed fee reflects the
  // real cart immediately — without waiting for the submit-time re-quote.
  // The fulfillmentContext quote was obtained at address-entry time (subtotal=0)
  // so its delivery_fee is always the base fee.  We recompute: if the cart
  // subtotal now meets the free-delivery threshold, show $0.
  const { free_delivery_minimum, delivery_fee: quotedFee } = fulfillmentContext.quote;
  const effectiveBaseFee =
    free_delivery_minimum > 0 && subtotal >= free_delivery_minimum ? 0 : quotedFee;
  const deliveryFee = liveQuote?.delivery_fee ?? effectiveBaseFee;
  const minimumOrder =
    liveQuote?.minimum_order_amount ??
    fulfillmentContext.quote.minimum_order_amount;
  // Locale-safe parse so comma-decimal guests ("2,50") aren't truncated.
  // Clamped to >= 0 so a typed "-5" can never understate the displayed total
  // the guest commits to. (DLV-GUEST-4)
  const wholeUnits = chargesWholeUnits(currency);
  const typedTip = tryParseLocaleDecimal(driverTip, {
    currency,
    locale: currentLanguage,
    roundWholeUnits: true,
  });
  const tipUnclear = driverTip.trim() !== "" && typedTip === null;
  const parsedTip = Math.max(0, typedTip ?? 0);
  const tipAmount = wholeUnits ? Math.round(parsedTip) : parsedTip;
  // Mirror backend ComputeBillTotals: apply each rate to the whole-cent subtotal
  // and round to what the currency can be charged in.
  const taxAmount = pricing?.tax ?? percentageCharge(subtotal, taxRate, currency);
  const serviceFeeAmount =
    pricing?.service_fee ?? percentageCharge(subtotal, serviceFeeRate, currency);
  const total =
    subtotal - discount + taxAmount + serviceFeeAmount + deliveryFee + tipAmount;

  // The last dish can sell out while the guest fills in this form.
  const message =
    error || (cart.length === 0 ? t("businessPage.checkout.cartEmpty") : "");

  // Before discounts, like the server: an offer never costs the guest the minimum.
  const meetsMinimum = subtotal >= minimumOrder;

  const clearFieldError = (field: ContactField) => {
    setFieldErrors((prev) => {
      if (!prev[field]) return prev;
      const next = { ...prev };
      delete next[field];
      return next;
    });
  };

  const handlePlaceOrder = async () => {
    const nextErrors: Partial<Record<ContactField, string>> = {};
    if (!customerName.trim()) {
      nextErrors.name = t("businessPage.checkout.nameRequired");
    }
    if (!customerPhone.trim()) {
      nextErrors.phone = t("businessPage.checkout.phoneRequired");
    }
    if (!customerEmail.trim()) {
      nextErrors.email = t("businessPage.guestDelivery.emailRequired");
    } else if (!EMAIL_REGEX.test(customerEmail.trim())) {
      nextErrors.email = t("businessPage.checkout.emailInvalid");
    }
    if (Object.keys(nextErrors).length > 0) {
      setFieldErrors(nextErrors);
      setError("");
      const firstInvalid = nextErrors.name
        ? nameRef.current
        : nextErrors.phone
          ? phoneRef.current
          : emailRef.current;
      window.setTimeout(() => firstInvalid?.focus(), 0);
      return;
    }
    setFieldErrors({});
    if (tipUnclear) {
      setError(amountExampleFor(t("bill.amountUnclear"), currency));
      return;
    }
    if (!meetsMinimum) {
      setError(
        (t("businessPage.checkout.belowMinimum", {
          subtotal: fmtCurrency(subtotal, currency),
          minimum: fmtCurrency(minimumOrder, currency),
        }) as string) ||
          `Order subtotal (${fmtCurrency(subtotal, currency)}) is below the delivery minimum (${fmtCurrency(minimumOrder, currency)}).`,
      );
      return;
    }
    if (cart.length === 0) {
      setError(t("businessPage.checkout.cartEmpty"));
      return;
    }

    setPlacing(true);
    setError("");

    // Re-quote with current subtotal to catch stale fees, zone changes, or
    // free-above-minimum eligibility that may have changed since the initial quote.
    // If the fee changed, show a one-time notice and block; the NEXT submit (flagged
    // via feeJustChangedRef) bypasses the re-quote block and proceeds.
    if (!feeJustChangedRef.current) {
      try {
        const freshQuote = await guestDeliveryApi.quote(businessId, {
          order_subtotal: asDollars(subtotal),
          delivery_address: fulfillmentContext.delivery_address,
          items: cartToCheckoutItems(cart),
        });

        const freshFee = freshQuote.delivery_fee;

        if (!freshQuote.eligible || !["quote_available", "below_minimum"].includes(freshQuote.reason_code)) {
          setError(localizeQuoteReason(freshQuote.reason_code, t));
          setPlacing(false);
          return;
        }

        // Keep the display accurate. Paying less than shown needs no
        // confirmation; paying more does, and the NEXT submit proceeds.
        setSubmitQuote({ cart, quote: freshQuote });
        const fresh = freshQuote.pricing;
        const freshTotal = fresh
          ? fresh.net_subtotal + fresh.tax + fresh.service_fee + freshFee + tipAmount
          : total;

        if (freshFee - deliveryFee > 0.001) {
          setChangeNotice("fee");
          feeJustChangedRef.current = true;
          setError(
            (t("businessPage.guestDelivery.feeChangedNotice", {
              fee: fmtCurrency(freshFee, currency),
            }) as string) ||
              (t("businessPage.checkout.feeChanged", {
                fee: fmtCurrency(freshFee, currency),
              }) as string) ||
              `Your order has changed; please review the updated delivery fee (${fmtCurrency(freshFee, currency)}) and click Place Order again to confirm.`,
          );
          setPlacing(false);
          return;
        }
        if (freshTotal - total > 0.001) {
          setChangeNotice("total");
          feeJustChangedRef.current = true;
          setError(
            t("businessPage.checkout.totalChanged", {
              total: fmtCurrency(freshTotal, currency),
            }) as string,
          );
          setPlacing(false);
          return;
        }

        setChangeNotice(null);
      } catch (e) {
        console.error("Delivery quote re-fetch failed", e);
        // Re-quote network failure is non-fatal — proceed with the original fee.
        // This prevents a failed quote endpoint from blocking all checkouts.
      }
    } else {
      // Second submit after fee-changed notice — reset flag and clear notice, then proceed.
      feeJustChangedRef.current = false;
      setChangeNotice(null);
    }

    try {
      const payload = {
        customer_name: customerName.trim(),
        customer_phone: customerPhone.trim(),
        customer_email: customerEmail.trim(),
        customer_locale: currentLanguage || undefined,
        delivery_address: fulfillmentContext.delivery_address,
        delivery_instructions: fulfillmentContext.delivery_instructions,
        contactless_delivery: fulfillmentContext.contactless_delivery,
        leave_at_door: fulfillmentContext.leave_at_door,
        notes: notes.trim() || undefined,
        driver_tip: tipAmount > 0 ? tipAmount : undefined,
        items: cartToCheckoutItems(cart),
      };
      // Retry-safe idempotency key: reused across a network-failure retry / reload
      // mid-submit so the backend replays the original order (HTTP 200 + duplicate)
      // instead of creating a second one. Bound to a fingerprint of the request
      // content so an EDITED cart mints a fresh id (an edited order must not be
      // deduped against the old one). Cleared only after a confirmed success.
      const requestId = getOrCreateCheckoutRequestId(
        businessId,
        computeCheckoutFingerprint(payload),
      );
      const result = await guestDeliveryApi.checkout(businessId, payload, {
        idempotencyKey: requestId,
      });

      clearCheckoutRequestId(businessId);
      onSuccess?.();
      onClose();
      // Online-payment orders must land on the pay page immediately: the
      // payment window is 15 minutes and the sweeper cancels unpaid orders,
      // so "notice the Pay Now card on the track page" is not a safe path.
      // The pay page self-redirects back to /track when the order is not
      // payable, and the track page keeps its Pay Now card as the fallback.
      const deliveryNumber = result.delivery_order.delivery_number;
      const awaitingOnlinePayment =
        result.delivery_order.payment_mode_stored === "online";
      router.push(
        deliveryGuestPath(
          deliveryNumber,
          awaitingOnlinePayment ? "pay" : "track",
          currentLanguage,
        ),
      );
    } catch (err) {
      const raw = getSafeApiErrorMessage(err, "");
      setError(raw ? localizeBackendError(raw, t) : t("businessPage.checkout.errorFallback"));
      setPlacing(false);
    }
  };

  const handleClose = () => {
    if (placing) return;
    setError("");
    setFieldErrors({});
    setChangeNotice(null);
    setSubmitQuote(null);
    feeJustChangedRef.current = false;
    onClose();
  };

  return (
    <Modal
      isOpen={isOpen}
      onClose={handleClose}
      size="2xl"
      scrollBehavior="inside"
      classNames={{
        base: "bg-white",
        header: "border-b border-warm-200",
        footer: "border-t border-warm-200",
      }}
    >
      <ModalContent>
        <ModalHeader className="flex flex-col gap-1">
          <div className="flex items-center gap-2">
            <ShoppingCart className="w-5 h-5 text-brand" />
            <span className="text-xl font-semibold text-ink-900">
              {(t("businessPage.checkout.title") as string) || "Complete your order"}
            </span>
          </div>
          <p className="text-sm font-normal text-ink-500">{businessName}</p>
        </ModalHeader>

        {/* A Card may shrink to nothing in this scrolling column. */}
        <ModalBody className="py-6 space-y-6 [&>*]:shrink-0">
          {/* Delivery summary */}
          <Card className="border border-emerald-200 bg-emerald-50">
            <CardBody className="space-y-2 py-4 [&>div>span:last-child]:ms-auto [&>div>span:last-child]:whitespace-nowrap [&>div]:flex-wrap [&>div]:gap-x-3">
              <div className="flex items-center gap-2 text-sm text-emerald-800 font-medium">
                <MapPin className="w-4 h-4" />
                <bdi>{deliveryAddressText(fulfillmentContext.delivery_address, currentLanguage)}</bdi>
              </div>
              {fulfillmentContext.quote.external_partner_links?.length ? (
                <div className="text-sm text-ink-600" data-testid="checkout-couriers">
                  <p>
                    {(t("businessPage.checkout.couriersNamed", {
                      names: fulfillmentContext.quote.external_partner_links
                        .map((link) => link.name)
                        .filter(Boolean)
                        .join(", "),
                    }) as string) || "Also available via {names}"}
                  </p>
                  <ul className="mt-1 flex flex-wrap gap-2">
                    {fulfillmentContext.quote.external_partner_links.map((link) => (
                      <li key={`${link.name}-${link.url}`}>
                        {/* Partner URLs are operator-configured data rendered on an
                            unauthenticated guest surface: only real web URLs are ever
                            linked, everything else degrades to plain text (#897). */}
                        {link.url && isSafeExternalTrackingUrl(link.url) ? (
                          <a
                            href={link.url}
                            target="_blank"
                            rel="noopener noreferrer"
                            className="font-medium text-brand underline-offset-2 hover:underline"
                          >
                            {link.name}
                          </a>
                        ) : (
                          <span className="font-medium text-ink-800">{link.name}</span>
                        )}
                      </li>
                    ))}
                  </ul>
                </div>
              ) : null}
              <div className="flex flex-wrap gap-3 text-sm text-ink-600">
                <span className="inline-flex items-center gap-1">
                  <Truck className="w-4 h-4 text-ink-400" />
                  {t("businessPage.checkout.feeLabel") || "Fee"}: {fmtCurrency(deliveryFee, currency)}
                </span>
                <span className="inline-flex items-center gap-1">
                  <Clock className="w-4 h-4 text-ink-400" />
                  ~
                  {t("businessPage.guestDelivery.minutesValue", {
                    minutes: fulfillmentContext.quote.estimated_total_minutes,
                  })}
                </span>
                {fulfillmentContext.quote.zone?.name ? (
                  <Chip size="sm" variant="flat" color="success">
                    {fulfillmentContext.quote.zone.name}
                  </Chip>
                ) : null}
              </div>
            </CardBody>
          </Card>

          {/* Order items */}
          <div>
            <h3 className="text-sm font-semibold text-ink-700 mb-3 uppercase tracking-wide">
              {(t("businessPage.checkout.cartLabel", {
                count: cart.reduce((s, i) => s + i.quantity, 0),
              }) as string) ||
                `Order items (${cart.reduce((s, i) => s + i.quantity, 0)})`}
            </h3>
            <div className="space-y-2">
              {cart.map((item) => {
                const lineTotal =
                  (item.unit_price + item.options.reduce((s, o) => s + o.price_change, 0)) *
                  item.quantity;
                return (
                  <div
                    key={item.key}
                    className="flex items-start justify-between gap-3 rounded-xl border border-warm-100 bg-warm-50 px-4 py-3"
                  >
                    <div className="flex-1 min-w-0">
                      <p className="font-medium text-ink-900 text-sm">{item.menu_item_name}</p>
                      {item.options.length > 0 && (
                        <p className="text-xs text-ink-500 mt-0.5">
                          {item.options.map((o) => o.name).join(", ")}
                        </p>
                      )}
                      <BundleChoiceSummary choices={item.choices} />
                      {item.special_requests && (
                        <p className="text-xs text-ink-500 mt-0.5 italic">
                          {(t("businessPage.checkout.noteLabel") as string) || "Note"}:{" "}
                          {item.special_requests}
                        </p>
                      )}
                    </div>
                    <div className="text-end shrink-0">
                      <p className="text-sm font-semibold text-ink-900">
                        {fmtCurrency(lineTotal, currency)}
                      </p>
                      <p className="text-xs text-ink-500">x{item.quantity}</p>
                    </div>
                  </div>
                );
              })}
            </div>
          </div>

          <Divider />

          {/* Contact information */}
          <form
            id="guest-delivery-checkout-form"
            className="space-y-4"
            noValidate
            onSubmit={(e) => {
              e.preventDefault();
              void handlePlaceOrder();
            }}
          >
            <button type="submit" hidden aria-hidden="true" tabIndex={-1} />
            <h3 className="text-sm font-semibold text-ink-700 mb-3 uppercase tracking-wide">
              {(t("businessPage.checkout.contactInfo") as string) || "Contact information"}
            </h3>
            <GuestDemoPersonalDataNotice className="mb-3" />
            <div className="grid grid-cols-1 gap-4">
              <AccessibleInput
                ref={nameRef}
                id="guest-delivery-checkout-name"
                label={(t("businessPage.checkout.fullName") as string) || "Full name"}
                placeholder={
                  (t("businessPage.checkout.fullNamePlaceholder") as string) || "John Doe"
                }
                value={customerName}
                onChange={(e) => {
                  setCustomerName(e.target.value);
                  clearFieldError("name");
                }}
                isRequired
                isInvalid={Boolean(fieldErrors.name)}
                errorMessage={fieldErrors.name}
                aria-invalid={Boolean(fieldErrors.name) || undefined}
                autoComplete="name"
              />
              <AccessibleInput
                ref={phoneRef}
                id="guest-delivery-checkout-phone"
                label={
                  (t("businessPage.checkout.phoneNumber") as string) || "Phone number"
                }
                placeholder={
                  (t("businessPage.checkout.phonePlaceholder") as string) ||
                  "+1 (555) 123-4567"
                }
                value={customerPhone}
                onChange={(e) => {
                  setCustomerPhone(e.target.value);
                  clearFieldError("phone");
                }}
                isRequired
                isInvalid={Boolean(fieldErrors.phone)}
                errorMessage={fieldErrors.phone}
                aria-invalid={Boolean(fieldErrors.phone) || undefined}
                autoComplete="tel"
                type="tel"
              />
              <AccessibleInput
                ref={emailRef}
                id="guest-delivery-checkout-email"
                label={
                  (t("businessPage.checkout.emailLabel") as string) || "Email"
                }
                placeholder={
                  (t("businessPage.checkout.emailPlaceholder") as string) || "john@example.com"
                }
                value={customerEmail}
                onChange={(e) => {
                  setCustomerEmail(e.target.value);
                  clearFieldError("email");
                }}
                isRequired
                isInvalid={Boolean(fieldErrors.email)}
                errorMessage={fieldErrors.email}
                aria-invalid={Boolean(fieldErrors.email) || undefined}
                autoComplete="email"
                type="email"
              />
            </div>
          </form>

          {/* Driver tip + order notes */}
          <div className="grid grid-cols-1 md:grid-cols-2 gap-4">
            <AccessibleInput
              label={
                (t("businessPage.checkout.driverTip") as string) || "Driver tip (optional)"
              }
              placeholder={
                (t("businessPage.checkout.tipPlaceholder") as string) || "0.00"
              }
              value={driverTip}
              // Tips can't be negative — strip minus signs at the input so the
              // field can never display an understated total. (DLV-GUEST-4)
              onChange={(e) => setDriverTip(e.target.value.replace(/-/g, ""))}
              isInvalid={tipUnclear}
              errorMessage={amountExampleFor(t("bill.amountUnclear"), currency)}
              type="text"
              inputMode={wholeUnits ? "numeric" : "decimal"}
              startContent={
                <span className="text-sm text-ink-400">
                  {currencySymbol(currency)}
                </span>
              }
            />
            <AccessibleTextarea
              label={
                (t("businessPage.checkout.orderNotes") as string) || "Order notes (optional)"
              }
              placeholder={
                (t("businessPage.checkout.orderNotesPlaceholder") as string) ||
                "Any special instructions for the kitchen..."
              }
              value={notes}
              onChange={(e) => setNotes(e.target.value)}
              minRows={2}
            />
          </div>

          {/* Price breakdown */}
          <Card className="border border-warm-200 bg-warm-50">
            <CardBody className="space-y-2 py-4">
              <div className="flex justify-between text-sm text-ink-700">
                <span>{t("businessPage.checkout.subtotal") || "Subtotal"}</span>
                <span>{fmtCurrency(subtotal, currency)}</span>
              </div>
              {discount > 0 && (
                <div
                  className="flex justify-between text-sm text-ink-700"
                  data-testid="checkout-discount"
                >
                  <span>{t("bill.discount")}</span>
                  <span>{fmtCurrency(-discount, currency)}</span>
                </div>
              )}
              {taxAmount > 0 && (
                <div className="flex justify-between text-sm text-ink-700">
                  <span>{t("businessPage.checkout.tax") || "Tax"}</span>
                  <span>{fmtCurrency(taxAmount, currency)}</span>
                </div>
              )}
              {serviceFeeAmount > 0 && (
                <div className="flex justify-between text-sm text-ink-700">
                  <span>{t("businessPage.checkout.serviceFee") || "Service fee"}</span>
                  <span>{fmtCurrency(serviceFeeAmount, currency)}</span>
                </div>
              )}
              <div className={`flex justify-between text-sm ${feeChanged ? "text-warning-700 font-medium" : "text-ink-700"}`}>
                <span>
                  {t("businessPage.checkout.deliveryFee") || "Delivery fee"}
                  {feeChanged ? ` (${t("businessPage.checkout.updated") || "updated"})` : ""}
                </span>
                <span>{fmtCurrency(deliveryFee, currency)}</span>
              </div>
              {tipAmount > 0 && (
                <div className="flex justify-between text-sm text-ink-700">
                  <span>{t("businessPage.checkout.driverTip") || "Driver tip"}</span>
                  <span>{fmtCurrency(tipAmount, currency)}</span>
                </div>
              )}
              <Divider />
              <div className="flex justify-between font-semibold text-ink-900">
                <span>{t("businessPage.checkout.total") || "Total"}</span>
                <span>{fmtCurrency(total, currency)}</span>
              </div>
              {!meetsMinimum && (
                <p className="text-xs text-warning-700 mt-1">
                  {(t("businessPage.checkout.addMoreForMinimum", {
                    amount: fmtCurrency(
                      minimumOrder - subtotal,
                      currency,
                    ),
                  }) as string) ||
                    `Add ${fmtCurrency(
                      minimumOrder - subtotal,
                      currency,
                    )} more to meet the delivery minimum.`}
                </p>
              )}
            </CardBody>
          </Card>

          {/* Payment-mode disclosure — the guest learns how payment works
              before committing the order, not on the tracking page. (DLV-GUEST-5) */}
          {paymentMode ? (
            <div
              className="flex items-center gap-2 rounded-xl border border-warm-200 bg-warm-50 px-4 py-3 text-sm text-ink-700"
              data-testid="payment-mode-disclosure"
            >
              {paymentMode === "online" ? (
                <CreditCard className="w-4 h-4 shrink-0 text-ink-500" />
              ) : (
                <Banknote className="w-4 h-4 shrink-0 text-ink-500" />
              )}
              <p>
                {paymentMode === "online"
                  ? (t("businessPage.checkout.payOnlineNotice") as string) ||
                    "You'll pay securely online once the restaurant accepts your order."
                  : (t("businessPage.checkout.payCashNotice") as string) ||
                    "You'll pay the driver in cash when your order arrives."}
              </p>
            </div>
          ) : null}
          {!paymentMode && settingsFailed ? (
            <div
              className="flex items-center justify-between gap-3 rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-sm text-amber-800"
              data-testid="payment-mode-unavailable"
            >
              <p>{t("businessPage.checkout.paymentModeUnavailable") as string}</p>
              <button
                type="button"
                onClick={() => void loadPaymentMode()}
                className="shrink-0 rounded-lg border border-amber-300 bg-white px-3 py-1.5 text-xs font-semibold text-amber-800"
              >
                {t("businessPage.checkout.paymentModeRetry") as string}
              </button>
            </div>
          ) : null}

        </ModalBody>

        <ModalFooter className="flex-wrap">
          {/* Next to the button, so the guest sees it wherever they scrolled to. */}
          {message ? (
            <div
              className={`flex w-full items-center gap-3 rounded-xl border px-3 py-2 ${
                changeNotice
                  ? "border-warning-200 bg-warning-50 text-warning-700"
                  : "border-danger-200 bg-danger-50 text-danger-700"
              }`}
              role={changeNotice ? "status" : "alert"}
              aria-live={changeNotice ? "polite" : "assertive"}
              data-testid="delivery-checkout-error"
            >
              <AlertCircle className="w-4 h-4 shrink-0" />
              <p className="min-w-0 break-words text-sm">{message}</p>
            </div>
          ) : null}
          <Button variant="light" onPress={handleClose} isDisabled={placing}>
            {(t("businessPage.checkout.cancel") as string) || "Cancel"}
          </Button>
          <Button
            color="primary"
            onPress={handlePlaceOrder}
            isLoading={placing}
            isDisabled={!meetsMinimum || cart.length === 0}
            className="h-auto min-h-10 whitespace-normal py-2"
            data-testid="place-order-btn"
          >
            {placing
              ? (t("businessPage.checkout.placingOrder") as string) || "Placing order..."
              : `${(t("businessPage.checkout.placeOrder") as string) || "Place order"} · ${fmtCurrency(total, currency)}`}
          </Button>
        </ModalFooter>
      </ModalContent>
    </Modal>
  );
}
