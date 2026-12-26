import React, { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useSimpleLocale } from "@/i18n/SimpleTranslationProvider";
import { numberForInput } from "@/lib/amountForInput";
import { Input, Switch } from "@nextui-org/react";
import type { DeliveryZoneDto } from "@/api/delivery";
import { asDollars } from "@/types/money";
import ConfirmationModal from "@/components/business/modals/ConfirmationModal";
import { DecimalInput } from "@/components/ui/DecimalInput";
import {
  tryParseLocaleDecimal,
  tryParseWholeNumber,
} from "@/lib/parseLocaleDecimal";
import { readMoneyField } from "./moneyField";
import { canActivateZone, zoneActivationBlockReason } from "./zoneActivation";

interface ZoneEditorProps {
  zone: DeliveryZoneDto;
  onChange: (zone: DeliveryZoneDto) => void;
  tString: (key: string) => string;
  // Pre-derived currency prefix ("$", "€", "AED"). Passed in by the
  // parent so we don't re-derive it per zone row.
  currencyPrefix?: string;
  currency?: string;
  /** An amount here cannot be read, so saving would keep the old one. */
  onMoneyInvalidChange?: (invalid: boolean) => void;
}

type MoneyKey = "delivery_fee" | "minimum_order_amount";

function parseIntInput(raw: string): number {
  const n = tryParseWholeNumber(raw) ?? parseInt(raw, 10);
  return isNaN(n) ? 0 : n;
}

function getStringArray(
  boundaries: Record<string, string[]> | undefined,
  key: string,
): string[] {
  return boundaries?.[key] ?? [];
}

function arrayToText(arr: string[]): string {
  return arr.join(", ");
}

function textToArray(text: string): string[] {
  return text
    .split(",")
    .map((s) => s.trim())
    .filter(Boolean);
}

/** The text as typed while it means the same list, else the list as text. */
function textForList(text: string, list: string[]): string {
  return arrayToText(textToArray(text)) === arrayToText(list)
    ? text
    : arrayToText(list);
}

export function ZoneEditor({
  zone,
  onChange,
  tString,
  currencyPrefix = "$",
  currency = "",
  onMoneyInvalidChange,
}: ZoneEditorProps) {
  const patch = (partial: Partial<DeliveryZoneDto>) => {
    onChange({ ...zone, ...partial });
  };

  const postalCodes = useMemo(
    () => getStringArray(zone.boundaries, "postal_codes"),
    [zone.boundaries],
  );
  const cities = useMemo(
    () => getStringArray(zone.boundaries, "cities"),
    [zone.boundaries],
  );

  // The raw text stays while typing so that commas survive, and is tidied when
  // the field is left. The list is reported on every change, so Save is there
  // at once.
  const [postalText, setPostalText] = useState(() => arrayToText(postalCodes));
  const [citiesText, setCitiesText] = useState(() => arrayToText(cities));
  // A3b: money fields as string state so "12." / "12,5" survive mid-edit
  // (parent zone.delivery_fee is a number — String(n) on change destroyed seps).
  const { locale } = useSimpleLocale();
  const fieldText = useCallback(
    (amount?: number) => numberForInput(amount ?? 0, locale, currency),
    [locale, currency],
  );
  const [feeText, setFeeText] = useState(() =>
    fieldText(zone.delivery_fee),
  );
  const [minimumText, setMinimumText] = useState(() =>
    fieldText(zone.minimum_order_amount),
  );
  // The amount being typed: what it was before, and what was reported last. It
  // is reported while typing so that Save is there at once (same as
  // ConfigurationSection); the text is only formatted when the field is left.
  const typing = useRef<
    { key: MoneyKey; before: number; reported: number } | undefined
  >(undefined);
  const typeMoney = (
    key: MoneyKey,
    text: string,
    setText: (text: string) => void,
  ) => {
    setText(text);
    const before =
      typing.current?.key === key ? typing.current.before : zone[key];
    // Unreadable: the amount from before, as when the field is left.
    const reported = readMoneyField(text, currency) ?? before;
    typing.current = { key, before, reported };
    if (reported !== zone[key]) patch({ [key]: asDollars(reported) });
  };
  const leaveMoney = (
    key: MoneyKey,
    text: string,
    setText: (text: string) => void,
  ) => {
    typing.current = undefined;
    const amount = readMoneyField(text, currency);
    if (amount === null) return;
    setText(fieldText(amount));
    patch({ [key]: asDollars(amount) });
  };
  const isTyping = (key: MoneyKey, amount: number) =>
    typing.current?.key === key && typing.current.reported === amount;
  // L3-40: confirm before activating; block activation when invalid.
  const [activateConfirmOpen, setActivateConfirmOpen] = useState(false);
  const [activationError, setActivationError] = useState<string | null>(null);

  useEffect(() => {
    setPostalText((text) => textForList(text, postalCodes));
  }, [zone.id, postalCodes]);

  useEffect(() => {
    setCitiesText((text) => textForList(text, cities));
  }, [zone.id, cities]);

  useEffect(() => {
    if (isTyping("delivery_fee", zone.delivery_fee)) return;
    setFeeText(fieldText(zone.delivery_fee));
  }, [zone.id, zone.delivery_fee, fieldText]);

  useEffect(() => {
    if (isTyping("minimum_order_amount", zone.minimum_order_amount)) return;
    setMinimumText(fieldText(zone.minimum_order_amount));
  }, [zone.id, zone.minimum_order_amount, fieldText]);

  const patchBoundary = (key: "postal_codes" | "cities", text: string) =>
    patch({
      boundaries: { ...(zone.boundaries ?? {}), [key]: textToArray(text) },
    });
  const typePostal = (text: string) => {
    setPostalText(text);
    patchBoundary("postal_codes", text);
  };
  const typeCities = (text: string) => {
    setCitiesText(text);
    patchBoundary("cities", text);
  };

  const requestActiveChange = (checked: boolean) => {
    setActivationError(null);
    if (!checked) {
      patch({ is_active: false });
      return;
    }
    const candidate: DeliveryZoneDto = {
      ...zone,
      boundaries: {
        ...(zone.boundaries ?? {}),
        postal_codes: textToArray(postalText),
        cities: textToArray(citiesText),
      },
    };
    const block = zoneActivationBlockReason(candidate);
    if (block === "name") {
      setActivationError(tString("focused.zones.activationNeedsName"));
      return;
    }
    if (block === "geography" || !canActivateZone(candidate)) {
      setActivationError(tString("focused.zones.activationNeedsGeography"));
      return;
    }
    setActivateConfirmOpen(true);
  };

  const confirmActivate = () => {
    patch({
      is_active: true,
      boundaries: {
        ...(zone.boundaries ?? {}),
        postal_codes: textToArray(postalText),
        cities: textToArray(citiesText),
      },
    });
    setActivateConfirmOpen(false);
  };

  const feeInvalid =
    feeText.trim() !== "" && tryParseLocaleDecimal(feeText, { currency }) === null;
  const minimumInvalid =
    minimumText.trim() !== "" && tryParseLocaleDecimal(minimumText, { currency }) === null;
  const moneyError = tString("focused.zones.invalidMoney");
  const anyMoneyInvalid = feeInvalid || minimumInvalid;
  useEffect(() => {
    onMoneyInvalidChange?.(anyMoneyInvalid);
    return () => onMoneyInvalidChange?.(false);
  }, [anyMoneyInvalid, onMoneyInvalidChange]);

  return (
    <div className="space-y-3 pt-2">
      <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
        <Input
          label={tString("focused.zones.name")}
          placeholder={tString("focused.zones.namePlaceholder")}
          value={zone.name}
          onValueChange={(v) => patch({ name: v })}
          variant="bordered"
        />
        <Input
          label={tString("focused.zones.priority")}
          type="number"
          min="1"
          step="1"
          value={String(zone.priority)}
          onChange={(e) => patch({ priority: parseIntInput(e.target.value) })}
          variant="bordered"
        />
      </div>

      <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
        <DecimalInput
          label={tString("focused.zones.fee")}
          min={0}
          step={0.01}
          maxFractionDigits={2}
          currency={currency}
          value={feeText}
          onValueChange={(text) => typeMoney("delivery_fee", text, setFeeText)}
          onBlur={() => leaveMoney("delivery_fee", feeText, setFeeText)}
          isInvalid={feeInvalid}
          errorMessage={feeInvalid ? moneyError : undefined}
          startContent={
            <span className="pointer-events-none text-sm text-ink-700">{currencyPrefix}</span>
          }
          variant="bordered"
          data-testid="zone-delivery-fee"
        />
        <DecimalInput
          label={tString("focused.zones.minimum")}
          min={0}
          step={0.01}
          maxFractionDigits={2}
          currency={currency}
          value={minimumText}
          onValueChange={(text) =>
            typeMoney("minimum_order_amount", text, setMinimumText)
          }
          onBlur={() =>
            leaveMoney("minimum_order_amount", minimumText, setMinimumText)
          }
          isInvalid={minimumInvalid}
          errorMessage={minimumInvalid ? moneyError : undefined}
          startContent={
            <span className="pointer-events-none text-sm text-ink-700">{currencyPrefix}</span>
          }
          variant="bordered"
          data-testid="zone-minimum-order"
        />
      </div>

      <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
        <Input
          label={tString("focused.zones.estimatedTime")}
          type="number"
          min="0"
          step="1"
          value={String(zone.estimated_time ?? 0)}
          onChange={(e) =>
            patch({ estimated_time: parseIntInput(e.target.value) })
          }
          variant="bordered"
        />
        <Input
          label={tString("focused.zones.cutoffBuffer")}
          type="number"
          min="0"
          step="1"
          value={String(zone.cutoff_buffer_minutes ?? 0)}
          onChange={(e) =>
            patch({ cutoff_buffer_minutes: parseIntInput(e.target.value) })
          }
          variant="bordered"
        />
      </div>

      <Input
        label={tString("focused.zones.postalCodes")}
        placeholder={tString("focused.zones.postalCodesHelp")}
        value={postalText}
        onValueChange={typePostal}
        onBlur={() => setPostalText(arrayToText(postalCodes))}
        variant="bordered"
        data-testid="zone-postal-codes"
      />

      <Input
        label={tString("focused.zones.cities")}
        placeholder={tString("focused.zones.citiesHelp")}
        value={citiesText}
        onValueChange={typeCities}
        onBlur={() => setCitiesText(arrayToText(cities))}
        variant="bordered"
        data-testid="zone-cities"
      />

      <div className="flex items-center justify-between rounded-2xl border border-warm-200 bg-white p-3">
        <p className="text-sm font-semibold text-ink-950">
          {zone.is_active
            ? tString("focused.zones.active")
            : tString("focused.zones.inactive")}
        </p>
        <Switch
          isSelected={zone.is_active}
          onValueChange={requestActiveChange}
          aria-label={tString("focused.zones.active")}
          data-testid="zone-active-switch"
          classNames={{
            wrapper: "group-data-[selected=true]:bg-brand",
          }}
        />
      </div>
      {activationError ? (
        <p
          className="text-xs text-rose-700"
          role="alert"
          data-testid="zone-activation-error"
        >
          {activationError}
        </p>
      ) : null}
      <ConfirmationModal
        isOpen={activateConfirmOpen}
        onOpenChange={() => setActivateConfirmOpen(false)}
        // getTranslation never returns falsy (it falls back to the
        // sentence-cased key leaf), so `|| "English literal"` here was dead
        // code that hid the missing keys — resolve the real strings instead.
        title={tString("focused.zones.activateConfirmTitle")}
        description={tString("focused.zones.activateConfirmBody")}
        confirmLabel={tString("focused.zones.activateConfirm")}
        cancelLabel={tString("focused.zones.cancel")}
        onConfirm={confirmActivate}
      />
    </div>
  );
}
