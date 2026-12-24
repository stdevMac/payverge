"use client";

import React, { useEffect, useRef, useState } from "react";
import { Button } from "@nextui-org/react";
import toast from "react-hot-toast";
import { cashRegisterApi } from "@/api/cashRegister";
import { DecimalInput } from "@/components/ui/DecimalInput";
import {
  btnPrimaryNextUI,
  btnSecondaryNextUI,
} from "@/components/ui/buttonStyles";
import { hasPerm } from "@/constants/permissions";
import { useStaffPermissionsContext } from "@/contexts/StaffPermissionsContext";
import { chargesWholeUnits } from "@/lib/currencyUnits";
import { parseChargedAmount } from "@/lib/parseLocaleDecimal";
import { asDollars } from "@/types/money";
import { PriceSuggestion } from "./modals/moneyField";

interface OpenCashDrawerProps {
  businessId: number | string;
  currency: string;
  /** The register's own suggestion; staff see it and can change it. */
  suggestedFloat: number;
  /** Why the drawer is needed here. */
  message: string;
  onOpened: () => void;
  /** Scrolls the question into view and focuses it, when a press asked for it. */
  autoFocus?: boolean;
  tString: (key: string) => string;
}

/** Opens the cash drawer where the payment is taken, asking what is in it. */
export function OpenCashDrawer({
  businessId,
  currency,
  suggestedFloat,
  message,
  onOpened,
  autoFocus = false,
  tString,
}: OpenCashDrawerProps) {
  const { isStaff, permissions } = useStaffPermissionsContext();
  const mayOpen = !isStaff || hasPerm(permissions, "cash_register:operate");
  const [float, setFloat] = useState(() =>
    suggestedFloat.toFixed(chargesWholeUnits(currency) ? 0 : 2),
  );
  const [opening, setOpening] = useState(false);
  const [attempted, setAttempted] = useState(false);
  const mountedRef = React.useRef(true);
  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
    };
  }, []);

  const boxRef = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!autoFocus) return;
    boxRef.current?.scrollIntoView?.({ block: "center" });
    boxRef.current
      ?.querySelector<HTMLElement>("input, button")
      ?.focus({ preventScroll: true });
  }, [autoFocus]);

  const value = parseChargedAmount(float, currency);
  const invalid = value === null || value < 0;

  const openDrawer = async () => {
    if (opening) return;
    if (value === null || value < 0) {
      setAttempted(true);
      return;
    }
    setOpening(true);
    try {
      await cashRegisterApi.openSession(String(businessId), {
        opening_float: asDollars(value),
        opening_note: tString("recordPayment.actions.openDrawer"),
      });
      onOpened();
    } catch {
      // Someone else may have opened it meanwhile; then there is nothing to fix.
      const current = await cashRegisterApi
        .getCurrent(String(businessId))
        .catch(() => null);
      if (current?.session?.status === "open") {
        onOpened();
      } else {
        toast.error(tString("recordPayment.errors.openDrawerFailed"));
      }
    } finally {
      if (mountedRef.current) setOpening(false);
    }
  };

  const checkAgain = async () => {
    if (opening) return;
    setOpening(true);
    try {
      const current = await cashRegisterApi.getCurrent(String(businessId));
      if (current?.session?.status === "open") onOpened();
      else toast(tString("recordPayment.drawer.stillClosed"));
    } catch {
      toast.error(tString("recordPayment.errors.cashSessionLookupFailed"));
    } finally {
      if (mountedRef.current) setOpening(false);
    }
  };

  if (!mayOpen) {
    return (
      <div
        ref={boxRef}
        className="space-y-3 rounded-xl border border-amber-200 bg-amber-50 p-3 text-sm text-amber-900"
        data-testid="cash-session-warning"
        role="status"
      >
        <p>{tString("recordPayment.drawer.askManager")}</p>
        <Button
          radius="full"
          variant="bordered"
          className={`min-h-11 ${btnSecondaryNextUI}`}
          isLoading={opening}
          onPress={() => void checkAgain()}
        >
          {tString("recordPayment.drawer.checkAgain")}
        </Button>
      </div>
    );
  }

  return (
    <div
      ref={boxRef}
      className="space-y-3 rounded-xl border border-amber-200 bg-amber-50 p-3 text-sm text-amber-900"
      data-testid="cash-session-warning"
      role="group"
      aria-label={message}
    >
      <p role="status">{message}</p>
      <DecimalInput
        label={tString("recordPayment.drawer.label")}
        description={tString("recordPayment.drawer.hint")}
        min={0}
        step={0.01}
        maxFractionDigits={2}
        currency={currency}
        value={float}
        onValueChange={setFloat}
        // Enter opens the drawer; it must not submit the payment around it.
        onKeyDown={(event) => {
          if (event.key !== "Enter") return;
          event.preventDefault();
          void openDrawer();
        }}
        isInvalid={invalid && (attempted || float.trim() !== "")}
        errorMessage={
          invalid && (attempted || float.trim() !== "")
            ? tString(
                value === null && float.trim() !== ""
                  ? "recordPayment.drawer.unreadable"
                  : "recordPayment.drawer.invalid",
              )
            : undefined
        }
        data-testid="cash-session-opening-float"
      />
      <PriceSuggestion
        value={float}
        currency={currency}
        onAccept={setFloat}
      />
      <Button
        radius="full"
        className={`min-h-11 ${btnPrimaryNextUI}`}
        isLoading={opening}
        onPress={() => void openDrawer()}
        data-testid="cash-session-open-drawer"
      >
        {tString("recordPayment.actions.openDrawer")}
      </Button>
    </div>
  );
}
