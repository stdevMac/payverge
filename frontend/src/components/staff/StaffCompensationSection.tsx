"use client";

import React, { useCallback, useEffect, useRef, useState } from "react";
import { useSimpleLocale } from "@/i18n/SimpleTranslationProvider";
import { numberForInput } from "@/lib/amountForInput";
import { DecimalInput } from "@/components/ui/DecimalInput";
import { tryParseLocaleDecimal } from "@/lib/parseLocaleDecimal";
import { SelectItem, Button } from "@nextui-org/react";
import { LabelledSelect } from "@/components/ui/LabelledSelect";
import { toast } from "react-hot-toast";
import {
  staffCompensationApi,
  type EmploymentType,
} from "@/api/staffCompensation";
import { asDollars } from "@/types/money";

export interface StaffCompensationSectionProps {
  businessId: string;
  staffId: number;
  /** Decides the decimal sign of filled amounts in Spanish. */
  currency?: string;
  labels: {
    title: string;
    subtitle: string;
    employmentType: string;
    employmentTypes: { unset: string; hourly: string; salaried: string };
    hourlyRate: string;
    annualSalary: string;
    save: string;
    saved: string;
    saveError: string;
    invalidAmount: string;
    /** Shown when the initial load fails for a real reason (not a 403). */
    loadError?: string;
  };
}

// Narrow an unknown thrown value to its HTTP status without an `any` cast.
function errStatus(err: unknown): number | undefined {
  if (err && typeof err === "object" && "response" in err) {
    return (err as { response?: { status?: number } }).response?.status;
  }
  return undefined;
}

/** Empty clears the pay; null is text that is not a usable amount. */
export function parsePay(text: string): number | null {
  if (!text.trim()) return 0;
  const amount = tryParseLocaleDecimal(text, { currency: "" });
  return amount !== null && amount >= 0 ? amount : null;
}

const EMPLOYMENT_TYPES: readonly EmploymentType[] = ["", "hourly", "salaried"];

export default function StaffCompensationSection({
  businessId,
  staffId,
  currency = "",
  labels,
}: StaffCompensationSectionProps) {
  const { locale } = useSimpleLocale();
  // A new language or currency must not load the pay again over typed text.
  const numberStyle = useRef({ locale, currency });
  numberStyle.current = { locale, currency };
  const [employmentType, setEmploymentType] = useState<EmploymentType>("");
  const [hourlyRate, setHourlyRate] = useState("");
  const [annualSalary, setAnnualSalary] = useState("");
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  // A real load failure (network/500) must not arm Save with zeros — that would
  // overwrite an existing pay record. A 403 (non-owner) is expected: the fields
  // stay empty and Save stays available (the server is the real gate, and an
  // owner who can read will have loaded the record). Only a non-403 error blocks.
  const [loadFailed, setLoadFailed] = useState(false);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setLoadFailed(false);
    staffCompensationApi
      .getCompensation(businessId, String(staffId))
      .then((comp) => {
        if (cancelled) return;
        setEmploymentType(comp.employment_type ?? "");
        setHourlyRate(
          comp.hourly_rate
            ? numberForInput(
                comp.hourly_rate,
                numberStyle.current.locale,
                numberStyle.current.currency,
              )
            : "",
        );
        setAnnualSalary(
          comp.annual_salary
            ? numberForInput(
                comp.annual_salary,
                numberStyle.current.locale,
                numberStyle.current.currency,
              )
            : "",
        );
      })
      .catch((err) => {
        if (cancelled) return;
        // 403 = non-owner (expected, no record to clobber). Any other failure
        // means we don't know the current values → block Save so we can't
        // overwrite a real record with zeros.
        if (errStatus(err) !== 403) setLoadFailed(true);
      })
      .finally(() => {
        if (!cancelled) setLoading(false);
      });
    return () => {
      cancelled = true;
    };
  }, [businessId, staffId]);

  const payInvalid =
    parsePay(hourlyRate) === null || parsePay(annualSalary) === null;

  const handleSave = useCallback(async () => {
    if (loadFailed || payInvalid) return;
    setSaving(true);
    try {
      await staffCompensationApi.updateCompensation(
        businessId,
        String(staffId),
        {
          employment_type: employmentType,
          hourly_rate: asDollars(parsePay(hourlyRate) ?? 0),
          annual_salary: asDollars(parsePay(annualSalary) ?? 0),
        },
      );
      toast.success(labels.saved);
    } catch {
      toast.error(labels.saveError);
    } finally {
      setSaving(false);
    }
  }, [
    businessId,
    staffId,
    employmentType,
    hourlyRate,
    annualSalary,
    labels,
    loadFailed,
    payInvalid,
  ]);

  return (
    <div className="mt-4 rounded-xl border border-gray-200 p-4">
      <p className="text-sm font-semibold text-gray-900">{labels.title}</p>
      <p className="text-[11px] text-gray-500">{labels.subtitle}</p>

      <div className="mt-3 grid grid-cols-1 gap-3 sm:grid-cols-3">
        <LabelledSelect
          label={labels.employmentType}
          size="sm"
          selectedKeys={[employmentType]}
          onSelectionChange={(keys) => {
            const next = String(Array.from(keys)[0] ?? "");
            if ((EMPLOYMENT_TYPES as readonly string[]).includes(next)) {
              setEmploymentType(next as EmploymentType);
            }
          }}
          isDisabled={loading || loadFailed}
        >
          <SelectItem key="">{labels.employmentTypes.unset}</SelectItem>
          <SelectItem key="hourly">{labels.employmentTypes.hourly}</SelectItem>
          <SelectItem key="salaried">
            {labels.employmentTypes.salaried}
          </SelectItem>
        </LabelledSelect>

        <DecimalInput
          min={0}
          currency=""
          size="sm"
          label={labels.hourlyRate}
          aria-label={labels.hourlyRate}
          value={hourlyRate}
          onValueChange={setHourlyRate}
          isInvalid={parsePay(hourlyRate) === null}
          errorMessage={labels.invalidAmount}
          isDisabled={loading || loadFailed}
        />

        <DecimalInput
          min={0}
          currency=""
          size="sm"
          label={labels.annualSalary}
          aria-label={labels.annualSalary}
          value={annualSalary}
          onValueChange={setAnnualSalary}
          isInvalid={parsePay(annualSalary) === null}
          errorMessage={labels.invalidAmount}
          isDisabled={loading || loadFailed}
        />
      </div>

      {loadFailed ? (
        <p className="mt-2 text-xs text-rose-600" role="alert">
          {labels.loadError ?? labels.saveError}
        </p>
      ) : null}

      <div className="mt-3 flex justify-end">
        <Button
          size="sm"
          color="primary"
          onPress={handleSave}
          isLoading={saving}
          isDisabled={loading || loadFailed || payInvalid}
        >
          {labels.save}
        </Button>
      </div>
    </div>
  );
}
