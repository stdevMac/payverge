import React, { useState, useEffect, useCallback } from "react";
import Image from "next/image";
import { Input, Link, SelectItem } from "@nextui-org/react";
import { CircleCheck, CircleAlert, Shield } from "lucide-react";
import {
  useSimpleLocale,
  getTranslation,
} from "@/i18n/SimpleTranslationProvider";
import { LabelledSelect } from "@/components/ui/LabelledSelect";
import { resolvePluginImageSrc } from "@/utils/pluginImages";
import {
  buildPayPalInitialConfig,
  hasSecretFormatError,
  isMaskedSecret,
  isSecretSatisfied,
} from "./configFields";
import {
  ProviderForm,
  ProviderFormFooter,
  WebhookAddress,
  formBlockers,
} from "./ProviderSetup";

const PAYPAL_APPS_PAGE = "https://developer.paypal.com/dashboard/applications";

/** Spelled as in PayPal's own event picker, which is in English. */
const PAYPAL_WEBHOOK_EVENTS = [
  "Checkout order",
  "Payment capture",
  "Customer dispute created",
] as const;

const CLIENT_ID_ID = "paypal-client-id";
const CLIENT_SECRET_ID = "paypal-client-secret";
const WEBHOOK_ID_ID = "paypal-webhook-id";
const BRAND_NAME_ID = "paypal-brand-name";

interface Plugin {
  id: number;
  name: string;
  display_name: string;
  description: string;
  image: string;
  category: string;
  version: string;
  features: string;
  is_enabled: boolean;
  config: string;
  config_schema?: string;
}

interface PayPalConfigProps {
  plugin: Plugin;
  config: Record<string, any>;
  onConfigChange: (config: Record<string, any>) => void;
  onSave: () => void;
  onCancel: () => void;
}

const paypalPanelClass =
  "rounded-2xl border border-warm-200/80 bg-white/90 p-5 shadow-sm shadow-warm-900/5 sm:p-6";
const paypalSectionTitleClass =
  "font-title text-base font-semibold tracking-0 text-ink-950";
const paypalCopyClass = "text-sm leading-6 text-ink-600";
const paypalLabelClass = "mb-2 block text-sm font-medium text-ink-700";
const paypalInputBaseClass =
  "h-12 w-full rounded-xl border-2 bg-white/90 px-4 text-sm text-ink-900 shadow-sm outline-none transition-colors";
const paypalInputDefaultClass =
  "border-warm-200 hover:border-brand/30 focus:border-brand";
const paypalInputInvalidClass = "border-rose-300 focus:border-rose-500";
const paypalStatusPillClass =
  "flex items-center gap-1 rounded-full border px-2.5 py-1 text-xs font-semibold";
const paypalHelpBoxClass =
  "rounded-2xl border border-warm-200 bg-warm-50/70 p-3 text-xs text-ink-700";

function normalizePayPalEnvironment(value: unknown): "sandbox" | "live" {
  if (typeof value !== "string") {
    return "sandbox";
  }

  const normalized = value.trim().toLowerCase();
  if (normalized === "live" || normalized === "production") {
    return "live";
  }

  return "sandbox";
}

export default function PayPalConfig({
  plugin,
  config,
  onConfigChange,
  onSave,
  onCancel,
}: PayPalConfigProps) {
  const { locale } = useSimpleLocale();

  // Translation helper
  const t = useCallback(
    (key: string): string => {
      const fullKey = `businessDashboard.dashboard.pluginManager.config.paypal.${key}`;
      const result = getTranslation(fullKey, locale);
      return Array.isArray(result) ? result[0] || key : (result as string);
    },
    [locale],
  );

  const tCommon = useCallback(
    (key: string): string => {
      const fullKey = `businessDashboard.dashboard.pluginManager.config.${key}`;
      const result = getTranslation(fullKey, locale);
      return Array.isArray(result) ? result[0] || key : (result as string);
    },
    [locale],
  );

  const [isConnected, setIsConnected] = useState(false);
  const [formData, setFormData] = useState(() => {
    const initial = buildPayPalInitialConfig(config);
    return {
      ...initial,
      environment: normalizePayPalEnvironment(initial.environment),
    };
  });
  const [environment, setEnvironment] = useState<"sandbox" | "live">(
    formData.environment,
  );

  const isClientIdValid = (clientId: string) =>
    Boolean(clientId) && clientId.length > 20 && clientId.length < 200;
  const isClientSecretValid = (clientSecret: string) =>
    Boolean(clientSecret) &&
    clientSecret.length > 20 &&
    clientSecret.length < 200;

  const credentialsValid = {
    clientId: isClientIdValid(formData.client_id),
    // client_secret is masked server-side; keeping the mask means "keep the
    // stored secret", so Save may proceed without re-entering it.
    clientSecret: isSecretSatisfied(formData.client_secret, isClientSecretValid),
  };
  const clientSecretFormatError = hasSecretFormatError(
    formData.client_secret,
    isClientSecretValid,
  );
  const webhookIdValid =
    typeof formData.webhook_id === "string" &&
    /^[A-Za-z0-9]+$/.test(formData.webhook_id.trim());

  useEffect(() => {
    if (
      config.environment &&
      normalizePayPalEnvironment(config.environment) !== config.environment
    ) {
      onConfigChange({
        ...config,
        environment: normalizePayPalEnvironment(config.environment),
      });
    }
  }, [config, onConfigChange]);

  useEffect(() => {
    setIsConnected(
      Boolean(
        plugin.is_enabled &&
          credentialsValid.clientId &&
          credentialsValid.clientSecret &&
          webhookIdValid,
      ),
    );

    // Update environment state
    setEnvironment(normalizePayPalEnvironment(formData.environment));
  }, [
    credentialsValid.clientId,
    credentialsValid.clientSecret,
    formData.environment,
    webhookIdValid,
    plugin.is_enabled,
  ]);

  const handleInputChange = (field: string, value: any) => {
    const normalizedValue =
      field === "environment" ? normalizePayPalEnvironment(value) : value;
    const newFormData = { ...formData, [field]: normalizedValue };
    setFormData(newFormData);
    onConfigChange(newFormData);
  };

  const blockers = formBlockers([
    {
      id: CLIENT_ID_ID,
      label: t("clientId"),
      value: formData.client_id,
      ok: credentialsValid.clientId,
    },
    {
      id: CLIENT_SECRET_ID,
      label: t("clientSecret"),
      value: formData.client_secret,
      ok: credentialsValid.clientSecret,
    },
    {
      id: WEBHOOK_ID_ID,
      label: t("webhookId"),
      value: formData.webhook_id,
      ok: webhookIdValid,
    },
  ]);

  return (
    <ProviderForm>
      {/* Header */}
      <div className="flex items-center gap-3">
        <div className="flex h-11 w-11 shrink-0 items-center justify-center rounded-2xl border border-warm-200 bg-white shadow-sm">
          <Image
            src={
              resolvePluginImageSrc(plugin) ?? "/images/plugins/paypal-logo.png"
            }
            alt={plugin.display_name}
            width={24}
            height={24}
            className="rounded"
          />
        </div>
        <div>
          <h3 className="font-title text-lg font-semibold text-ink-950">
            {t("title")}
          </h3>
          <p className={paypalCopyClass}>{t("description")}</p>
        </div>
      </div>

      {/* Connection Status */}
      <div className={paypalPanelClass}>
        <div className="flex items-center justify-between mb-4">
          <h4 className={paypalSectionTitleClass}>
            {tCommon("connectionStatus")}
          </h4>
          {isConnected ? (
            <span className={`${paypalStatusPillClass} border-emerald-200 bg-emerald-50 text-emerald-700`}>
              <CircleCheck className="w-3 h-3" />
              {tCommon("connected")}
            </span>
          ) : (
            <span className={`${paypalStatusPillClass} border-warm-200 bg-warm-50 text-ink-700`}>
              <CircleAlert className="w-3 h-3" />
              {tCommon("notConnected")}
            </span>
          )}
        </div>
        <div className="space-y-3">
          {isConnected ? (
            <div className="space-y-2">
              <p className="flex items-center gap-2 text-sm text-ink-700">
                <CircleCheck size={16} className="text-emerald-600" />
                {t("credentialsConfigured")}
              </p>
              <p className="flex items-center gap-2 text-sm text-ink-700">
                <Shield size={16} className="text-brand" />
                {t("environment")}:{" "}
                <span className="font-medium">
                  {environment === "sandbox"
                    ? t("sandboxTesting")
                    : t("liveProduction")}
                </span>
              </p>
              <div className="flex items-center gap-2 text-sm text-ink-700">
                <Shield size={16} className="text-brand" />
                <span>{t("secureConnection")}</span>
              </div>
            </div>
          ) : (
            <p className={paypalCopyClass}>{t("connectAccountMessage")}</p>
          )}
        </div>
      </div>

      {/* PayPal Credentials */}
      <div className={paypalPanelClass}>
        <h4 className={`${paypalSectionTitleClass} mb-4`}>
          {t("apiConfiguration")}
        </h4>
        {/* flex + gap, not space-y: space-y overrides the top margin NextUI gives
            a field with an outside label, and the label lands on the line above. */}
        <div className="flex flex-col gap-4">
          <LabelledSelect
            label={t("environment")}
            description={t("environmentDescription")}
            selectedKeys={[formData.environment]}
            onSelectionChange={(keys) => {
              const next = Array.from(keys)[0] as string | undefined;
              if (!next) return;
              handleInputChange("environment", next);
              setEnvironment(next as "sandbox" | "live");
            }}
            variant="bordered"
            labelPlacement="outside"
          >
            {[
              { key: "sandbox", label: t("sandbox") },
              { key: "live", label: t("production") },
            ].map((opt) => (
              <SelectItem key={opt.key} textValue={opt.label}>
                {opt.label}
              </SelectItem>
            ))}
          </LabelledSelect>

          <div className="border-t border-warm-200/80" />

          {/* API Credentials */}
          <div className="flex flex-col gap-4">
            <div className={paypalHelpBoxClass}>
              <p className="mb-1 font-medium">{t("credentialsHelpTitle")}</p>
              <ol className="list-inside list-decimal space-y-1">
                <li>
                  {t("credentialsHelpGoTo")}{" "}
                  <Link
                    href={PAYPAL_APPS_PAGE}
                    target="_blank"
                    rel="noopener noreferrer"
                    size="sm"
                    underline="always"
                  >
                    PayPal Developer
                  </Link>
                </li>
                <li>{t("credentialsHelpCreateApp")}</li>
                <li>{t("credentialsHelpCopyKeys")}</li>
              </ol>
            </div>
            <Input
              id={CLIENT_ID_ID}
              autoComplete="off"
              label={
                <>
                  {t("clientId")} <span className="text-rose-500">*</span>
                </>
              }
              aria-label={t("clientId")}
              placeholder={t("clientIdPlaceholder")}
              value={formData.client_id}
              onValueChange={(value) => handleInputChange("client_id", value)}
              variant="bordered"
              labelPlacement="outside"
              isInvalid={!!formData.client_id && !credentialsValid.clientId}
              errorMessage={
                formData.client_id && !credentialsValid.clientId
                  ? t("clientIdDescription")
                  : undefined
              }
              description={
                credentialsValid.clientId ? (
                  <span className="inline-flex items-center gap-1 text-xs font-medium text-emerald-700">
                    <CircleCheck className="h-3 w-3" />
                    {t("validFormat")}
                  </span>
                ) : undefined
              }
            />

            <Input
              id={CLIENT_SECRET_ID}
              autoComplete="off"
              type="password"
              label={
                <>
                  {t("clientSecret")} <span className="text-rose-500">*</span>
                </>
              }
              aria-label={t("clientSecret")}
              placeholder={t("clientSecretPlaceholder")}
              value={formData.client_secret}
              onValueChange={(value) =>
                handleInputChange("client_secret", value)
              }
              variant="bordered"
              labelPlacement="outside"
              isInvalid={clientSecretFormatError}
              errorMessage={
                clientSecretFormatError
                  ? t("clientSecretDescription")
                  : undefined
              }
              description={
                isMaskedSecret(formData.client_secret) ? (
                  t("secretSavedHint")
                ) : isClientSecretValid(formData.client_secret) ? (
                  <span className="inline-flex items-center gap-1 text-xs font-medium text-emerald-700">
                    <CircleCheck className="h-3 w-3" />
                    {t("validFormat")}
                  </span>
                ) : undefined
              }
            />

            <WebhookAddress
              provider="paypal"
              hint={t("webhookInfo")}
              events={PAYPAL_WEBHOOK_EVENTS}
              testId="paypal-webhook-url"
            />

            <div>
              <label htmlFor={WEBHOOK_ID_ID} className={paypalLabelClass}>
                {t("webhookId")} <span className="text-rose-500">*</span>
              </label>
              <input
                id={WEBHOOK_ID_ID}
                autoComplete="off"
                aria-invalid={Boolean(formData.webhook_id) && !webhookIdValid}
                type="text"
                placeholder={t("webhookIdPlaceholder")}
                value={formData.webhook_id}
                onChange={(e) =>
                  handleInputChange("webhook_id", e.target.value)
                }
                className={`${paypalInputBaseClass} ${
                  formData.webhook_id && !webhookIdValid
                    ? paypalInputInvalidClass
                    : paypalInputDefaultClass
                }`}
              />
              {formData.webhook_id && !webhookIdValid && (
                <p className="mt-1 text-xs text-rose-600">
                  {t("webhookIdDescription")}
                </p>
              )}
            </div>

            <div>
              <label htmlFor={BRAND_NAME_ID} className={paypalLabelClass}>
                {t("brandName")}{" "}
                <span className="text-xs text-ink-500">
                  ({tCommon("common.optional")})
                </span>
              </label>
              <input
                id={BRAND_NAME_ID}
                type="text"
                maxLength={127}
                placeholder={t("brandNamePlaceholder")}
                value={formData.brand_name}
                onChange={(e) =>
                  handleInputChange("brand_name", e.target.value)
                }
                className={`${paypalInputBaseClass} ${paypalInputDefaultClass}`}
              />
              <p className="mt-1 text-xs text-ink-600">{t("brandNameInfo")}</p>
            </div>
          </div>
        </div>
      </div>

      <div className="border-t border-warm-200/80" />

      <ProviderFormFooter
        blockers={blockers}
        onSave={onSave}
        onCancel={onCancel}
      />
    </ProviderForm>
  );
}
