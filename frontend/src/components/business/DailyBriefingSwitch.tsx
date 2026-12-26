"use client";

import React, { useEffect, useState } from "react";
import { Switch } from "@nextui-org/react";
import { getBusiness, updateBusiness } from "@/api/business";
import { PanelFailure } from "@/components/ui/AsyncState";
import { useToast } from "@/contexts/ToastContext";

/** Turns the daily briefing email on or off for one restaurant. */
export function DailyBriefingSwitch({
  businessId,
  accountOff,
  tString,
}: {
  businessId: number;
  /** The owner's account switch stops the briefing for every restaurant. */
  accountOff: boolean;
  tString: (key: string) => string;
}) {
  const { showSuccess, showError } = useToast();
  const [enabled, setEnabled] = useState<boolean | null>(null);
  const [failed, setFailed] = useState(false);
  const [attempt, setAttempt] = useState(0);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    let cancelled = false;
    setEnabled(null);
    setFailed(false);
    getBusiness(businessId)
      .then((business) => {
        if (!cancelled) setEnabled(business.daily_briefing_enabled !== false);
      })
      .catch(() => {
        if (!cancelled) setFailed(true);
      });
    return () => {
      cancelled = true;
    };
  }, [businessId, attempt]);

  const save = async (value: boolean) => {
    setEnabled(value);
    setSaving(true);
    try {
      await updateBusiness(businessId, { daily_briefing_enabled: value });
      showSuccess(
        tString("messages.updateSuccess"),
        tString("messages.updateSuccessDescription"),
        2000,
      );
    } catch {
      setEnabled(!value);
      showError(
        tString("messages.updateFailedTitle"),
        tString("messages.updateFailed"),
        4000,
      );
    } finally {
      setSaving(false);
    }
  };

  const label = tString("notifications.venueBriefing");
  if (failed) {
    return (
      <PanelFailure
        title={label}
        message={tString("notifications.loadFailed")}
        retryLabel={tString("businessPage.retryLoad")}
        onRetry={() => setAttempt((n) => n + 1)}
      />
    );
  }
  return (
    <div
      className="flex items-center justify-between gap-4 rounded-2xl border border-warm-200/70 bg-white/75 px-3 py-3 shadow-sm shadow-warm-900/5"
      data-storage-scope="business"
    >
      <div className="min-w-0">
        <p className="text-sm font-semibold text-ink-950">{label}</p>
        <p className="text-xs text-warm-600">
          {tString(
            accountOff
              ? "notifications.venueBriefingAccountOff"
              : "notifications.venueBriefingDesc",
          )}
        </p>
      </div>
      <Switch
        isSelected={enabled === true && !accountOff}
        isDisabled={enabled === null || saving || accountOff}
        onValueChange={save}
        size="sm"
        aria-label={label}
      />
    </div>
  );
}
