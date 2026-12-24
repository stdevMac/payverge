"use client";

import React, { useCallback, useState } from "react";
import { Copy } from "lucide-react";
import toast from "react-hot-toast";
import {
  useSimpleLocale,
  getTranslation,
} from "@/i18n/SimpleTranslationProvider";
import { getPublicConfig } from "@/config/publicConfig";
import { btnPrimary, btnSecondary } from "@/components/ui/buttonStyles";

export type CardProvider = "stripe" | "paypal" | "mercadopago";

/** Where a provider has to send its notifications: this server's public API. */
export function providerWebhookUrl(provider: CardProvider): string {
  const { apiUrl, publicUrl } = getPublicConfig();
  const path = `${apiUrl}/webhooks/${provider}`;
  return /^https?:\/\//.test(apiUrl) ? path : `${publicUrl}${path}`;
}

/** The server answered that it has no app for one-click connect. */
export function isConnectNotConfigured(error: unknown): boolean {
  return (
    (error as { response?: { status?: number } } | null)?.response?.status ===
    503
  );
}

function useConfigCopy() {
  const { locale } = useSimpleLocale();
  return useCallback(
    (key: string): string => {
      const result = getTranslation(
        `businessDashboard.dashboard.pluginManager.config.${key}`,
        locale,
      );
      return Array.isArray(result) ? result[0] || key : (result as string);
    },
    [locale],
  );
}

/** The one sentence shown in place of a Connect button that could only fail. */
export function ConnectUnavailableNote() {
  const t = useConfigCopy();
  return (
    <p role="status" className="text-sm leading-6 text-ink-600">
      {t("connectUnavailable")}
    </p>
  );
}

interface WebhookAddressProps {
  provider: CardProvider;
  /** What to do with the address, in one or two sentences. */
  hint: string;
  /** Event names exactly as the provider's own page spells them. */
  events?: readonly string[];
  testId?: string;
}

export function WebhookAddress({
  provider,
  hint,
  events,
  testId,
}: WebhookAddressProps) {
  const t = useConfigCopy();
  const url = providerWebhookUrl(provider);

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(url);
      toast.success(t("webhookAddress.copied"));
    } catch {
      toast.error(t("webhookAddress.copyFailed"));
    }
  };

  return (
    <div className="rounded-2xl border border-warm-200 bg-warm-50/70 p-3 text-xs text-ink-700">
      <p className="font-medium">{t("webhookAddress.label")}</p>
      <div className="mt-2 flex flex-col gap-2 sm:flex-row sm:items-center">
        <code
          className="min-w-0 flex-1 select-all break-all rounded-lg border border-warm-200 bg-white px-3 py-2"
          data-testid={testId}
        >
          {url}
        </code>
        <button
          type="button"
          onClick={() => void copy()}
          aria-label={t("webhookAddress.copyLabel")}
          className={`${btnSecondary} shrink-0 justify-center`}
        >
          <Copy className="h-4 w-4" aria-hidden="true" />
          {t("webhookAddress.copy")}
        </button>
      </div>
      <p className="mt-2 leading-5">{hint}</p>
      {events && events.length > 0 ? (
        <>
          <p className="mt-3 font-medium">{t("webhookAddress.events")}</p>
          <ul className="mt-1 grid gap-x-4 gap-y-1 sm:grid-cols-2">
            {events.map((event) => (
              <li key={event} className="break-all font-mono text-[11px]">
                {event}
              </li>
            ))}
          </ul>
        </>
      ) : null}
    </div>
  );
}

export interface FormBlocker {
  /** DOM id of the input. */
  id: string;
  label: string;
  problem: "missing" | "invalid";
}

/** Drops the entries whose field is fine. */
export function formBlockers(
  fields: Array<{ id: string; label: string; value: unknown; ok: boolean }>,
): FormBlocker[] {
  return fields
    .filter((field) => !field.ok)
    .map(({ id, label, value }) => ({
      id,
      label,
      problem: String(value ?? "").trim() ? "invalid" : "missing",
    }));
}

/**
 * The form around a provider's fields. Enter in a field presses Save, the only
 * submit button; ProviderFormFooter does the work in its click handler.
 */
export function ProviderForm({ children }: { children: React.ReactNode }) {
  return (
    <form
      noValidate
      onSubmit={(event) => event.preventDefault()}
      className="space-y-6"
    >
      {children}
    </form>
  );
}

interface ProviderFormFooterProps {
  blockers: FormBlocker[];
  onSave: () => void;
  onCancel: () => void;
  /**
   * Keep quiet until Save is pressed. For an untouched form beside a working
   * Connect button, where nothing needs typing at all.
   */
  quiet?: boolean;
  /** Bring a field into view; the default focuses it by id. */
  onGoToField?: (id: string) => void;
}

/**
 * Save stays pressable. While something is missing it names the field, and
 * pressing either the name or Save goes straight to it.
 */
export function ProviderFormFooter({
  blockers,
  onSave,
  onCancel,
  quiet = false,
  onGoToField = focusField,
}: ProviderFormFooterProps) {
  const t = useConfigCopy();
  const [pressed, setPressed] = useState(false);
  const showBlockers = !quiet || pressed;

  const handleSave = () => {
    if (blockers.length === 0) {
      onSave();
      return;
    }
    setPressed(true);
    onGoToField(blockers[0].id);
  };

  const renderGroup = (problem: FormBlocker["problem"]) => {
    const group = blockers.filter((blocker) => blocker.problem === problem);
    if (group.length === 0) return null;
    const [before, after = ""] = t(
      problem === "missing" ? "missing" : "checkField",
    ).split("{field}");
    return (
      <p>
        {before}
        {group.map((blocker, index) => (
          <React.Fragment key={blocker.id}>
            {index > 0 ? ", " : null}
            <button
              type="button"
              onClick={() => onGoToField(blocker.id)}
              className="inline-flex min-h-11 items-center rounded font-medium text-brand underline underline-offset-2 hover:text-brand-dark focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand [@media(hover:hover)_and_(pointer:fine)]:min-h-0"
            >
              {blocker.label}
            </button>
          </React.Fragment>
        ))}
        {after}
      </p>
    );
  };

  return (
    <div className="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      <div
        data-testid="provider-form-blockers"
        className="min-w-0 text-sm text-ink-600"
      >
        {showBlockers ? renderGroup("missing") : null}
        {showBlockers ? renderGroup("invalid") : null}
      </div>
      <div className="flex shrink-0 justify-end gap-3">
        <button type="button" onClick={onCancel} className={btnSecondary}>
          {t("cancel")}
        </button>
        <button type="submit" onClick={handleSave} className={btnPrimary}>
          {t("save")}
        </button>
      </div>
    </div>
  );
}

export function focusField(id: string): void {
  document.getElementById(id)?.focus();
}
