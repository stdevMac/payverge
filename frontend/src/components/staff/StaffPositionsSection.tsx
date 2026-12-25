"use client";

import React, { useCallback, useEffect, useRef, useState } from "react";
import { useSimpleLocale } from "@/i18n/SimpleTranslationProvider";
import { numberForInput } from "@/lib/amountForInput";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { Button, Checkbox, Chip, Spinner } from "@nextui-org/react";
import { toast } from "react-hot-toast";
import { positionsApi, type Position } from "@/api/positions";
import { asDollars } from "@/types/money";
import { DecimalInput } from "@/components/ui/DecimalInput";
import { parsePay } from "./StaffCompensationSection";

export interface StaffPositionsSectionProps {
  businessId: string;
  staffId: number;
  /** Pay rates are payroll:write on the server, so owners only. */
  canSetRate?: boolean;
  /** Decides the decimal sign of a filled rate in Spanish. */
  currency?: string;
  labels: {
    title: string;
    subtitle: string;
    empty: string;
    primary: string;
    makePrimary: string;
    rate: string;
    rateHint: string;
    saveRate: string;
    rateSaved: string;
    ratedError: string;
    saveError: string;
    invalidAmount: string;
    loadError: string;
    retry: string;
    loading: string;
  };
}

function errStatus(err: unknown): number | undefined {
  return (err as { response?: { status?: number } })?.response?.status;
}

/**
 * The positions one staff member works. Open shifts, swaps, department chat and
 * department notices only reach people linked to a position here.
 */
export default function StaffPositionsSection({
  businessId,
  staffId,
  canSetRate = false,
  currency = "",
  labels,
}: StaffPositionsSectionProps) {
  const queryClient = useQueryClient();
  const [busy, setBusy] = useState(false);

  // Same key as PositionsManager's consumers; a change there refreshes both.
  const positionsQuery = useQuery({
    queryKey: ["positions", businessId],
    queryFn: () => positionsApi.list(businessId),
  });
  const linksKey = ["positions", businessId, "staff", staffId];
  const linksQuery = useQuery({
    queryKey: linksKey,
    queryFn: () => positionsApi.listForStaff(businessId, staffId),
  });

  const positions = positionsQuery.data ?? [];
  const links = linksQuery.data ?? [];
  const assigned = positions.filter((p) =>
    links.some((l) => l.position_id === p.id),
  );
  // A link to a retired position is not listed, so it does not count as primary.
  const primaryId = assigned.find((p) =>
    links.some((l) => l.position_id === p.id && l.is_primary),
  )?.id;

  const change = async (action: () => Promise<void>) => {
    setBusy(true);
    try {
      await action();
    } catch (err) {
      toast.error(
        errStatus(err) === 403 ? labels.ratedError : labels.saveError,
      );
    } finally {
      // Also after a failure: the first of two calls may have been saved.
      await linksQuery.refetch();
      void queryClient.invalidateQueries({
        queryKey: ["coverage", businessId],
      });
      void queryClient.invalidateQueries({ queryKey: ["chat", businessId] });
      setBusy(false);
    }
  };

  const toggle = (position: Position, checked: boolean) =>
    change(async () => {
      if (checked) {
        await positionsApi.assign(
          businessId,
          staffId,
          position.id,
          primaryId === undefined,
        );
        return;
      }
      await positionsApi.unassign(businessId, staffId, position.id);
      const next = assigned.find((p) => p.id !== position.id);
      if (position.id === primaryId && next) {
        await positionsApi.assign(businessId, staffId, next.id, true);
      }
    });

  const loading = positionsQuery.isLoading || linksQuery.isLoading;
  const failed = positionsQuery.isError || linksQuery.isError;

  return (
    <div className="mt-4 rounded-xl border border-warm-200 p-4">
      <p className="text-sm font-semibold text-ink-950">{labels.title}</p>
      <p className="text-[11px] text-ink-500">{labels.subtitle}</p>
      {canSetRate && assigned.length > 0 ? (
        <p className="mt-1 text-[11px] text-ink-500">{labels.rateHint}</p>
      ) : null}
      {loading ? (
        <div className="mt-3 flex justify-center">
          <Spinner size="sm" role="status" aria-label={labels.loading} />
        </div>
      ) : failed ? (
        <div className="mt-3 flex items-center justify-between">
          <p className="text-xs text-rose-600" role="alert">
            {labels.loadError}
          </p>
          <Button
            size="sm"
            variant="light"
            onPress={() => {
              void positionsQuery.refetch();
              void linksQuery.refetch();
            }}
          >
            {labels.retry}
          </Button>
        </div>
      ) : positions.length === 0 ? (
        <p className="mt-3 text-sm text-ink-500">{labels.empty}</p>
      ) : (
        <ul className="mt-3 flex flex-col gap-2">
          {positions.map((position) => {
            const isAssigned = assigned.includes(position);
            return (
              <li
                key={position.id}
                className="flex flex-wrap items-center justify-between gap-2 rounded-lg bg-warm-50 px-3 py-2"
              >
                <Checkbox
                  size="sm"
                  isSelected={isAssigned}
                  isDisabled={busy}
                  onValueChange={(checked) => void toggle(position, checked)}
                >
                  {position.name}
                  {position.department ? ` (${position.department})` : ""}
                </Checkbox>
                {isAssigned ? (
                  <div className="flex flex-wrap items-center gap-2">
                    {position.id === primaryId ? (
                      <Chip size="sm" variant="flat" color="primary">
                        {labels.primary}
                      </Chip>
                    ) : (
                      <Button
                        size="sm"
                        variant="light"
                        isDisabled={busy}
                        aria-label={`${labels.makePrimary}: ${position.name}`}
                        onPress={() =>
                          void change(() =>
                            positionsApi.assign(
                              businessId,
                              staffId,
                              position.id,
                              true,
                            ),
                          )
                        }
                      >
                        {labels.makePrimary}
                      </Button>
                    )}
                    {canSetRate ? (
                      <PositionRate
                        businessId={businessId}
                        staffId={staffId}
                        position={position}
                        currency={currency}
                        labels={labels}
                      />
                    ) : null}
                  </div>
                ) : null}
              </li>
            );
          })}
        </ul>
      )}
    </div>
  );
}

function PositionRate({
  businessId,
  staffId,
  position,
  currency,
  labels,
}: {
  businessId: string;
  staffId: number;
  position: Position;
  currency: string;
  labels: StaffPositionsSectionProps["labels"];
}) {
  const { locale } = useSimpleLocale();
  // A new language or currency must not load the pay again over typed text.
  const numberStyle = useRef({ locale, currency });
  numberStyle.current = { locale, currency };
  const [rate, setRate] = useState("");
  // Until the stored rate is known, saving could overwrite it with nothing.
  const [loaded, setLoaded] = useState(false);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    let cancelled = false;
    setLoaded(false);
    positionsApi
      .getRate(businessId, staffId, position.id)
      .then((value) => {
        if (cancelled) return;
        setRate(
          value
            ? numberForInput(
                value,
                numberStyle.current.locale,
                numberStyle.current.currency,
              )
            : "",
        );
        setLoaded(true);
      })
      .catch(() => {
        if (!cancelled) toast.error(labels.loadError);
      });
    return () => {
      cancelled = true;
    };
  }, [businessId, staffId, position.id, labels.loadError]);

  const amount = parsePay(rate);

  const save = useCallback(async () => {
    if (amount === null) return;
    setSaving(true);
    try {
      await positionsApi.setRate(
        businessId,
        staffId,
        position.id,
        asDollars(amount),
      );
      toast.success(labels.rateSaved);
    } catch {
      toast.error(labels.saveError);
    } finally {
      setSaving(false);
    }
  }, [businessId, staffId, position.id, amount, labels]);

  return (
    <>
      <DecimalInput
        min={0}
        currency=""
        size="sm"
        className="w-28"
        aria-label={`${labels.rate}: ${position.name}`}
        placeholder={labels.rate}
        value={rate}
        onValueChange={setRate}
        isInvalid={amount === null}
        errorMessage={labels.invalidAmount}
        isDisabled={!loaded}
      />
      <Button
        size="sm"
        variant="flat"
        aria-label={`${labels.saveRate}: ${position.name}`}
        isLoading={saving}
        isDisabled={!loaded || amount === null}
        onPress={() => void save()}
      >
        {labels.saveRate}
      </Button>
    </>
  );
}
