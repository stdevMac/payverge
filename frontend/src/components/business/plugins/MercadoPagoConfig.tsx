import React, {
  useState,
  useEffect,
  useCallback,
  useMemo,
  useRef,
} from "react";
import Image from "next/image";
import {
  Accordion,
  AccordionItem,
  Button,
  Chip,
  Input,
  Link,
  Modal,
  ModalBody,
  ModalContent,
  ModalFooter,
  ModalHeader,
  SelectItem,
  Slider,
  useDisclosure,
} from "@nextui-org/react";
import { LabelledSelect } from "@/components/ui/LabelledSelect";
import {
  CircleCheck,
  CircleAlert,
  Settings,
  Link2,
  Unlink,
} from "lucide-react";
import toast from "react-hot-toast";
import { useBackToClose } from "@/components/business/modals/useBackToClose";
import {
  useSimpleLocale,
  getTranslation,
} from "@/i18n/SimpleTranslationProvider";
import { businessPluginAPI } from "@/api/plugins";
import { PLUGIN } from "@/constants/plugins";
import {
  buildMercadoPagoInitialConfig,
  hasSecretFormatError,
  isMaskedSecret,
  isSecretSatisfied,
} from "./configFields";
import {
  MERCADO_PAGO_COUNTRIES,
  isMercadoPagoCountry,
  mercadoPagoCountryCode,
} from "@/utils/pluginMarketplaceOrder";
import {
  ConnectUnavailableNote,
  ProviderForm,
  ProviderFormFooter,
  WebhookAddress,
  focusField,
  formBlockers,
  isConnectNotConfigured,
  providerWebhookUrl,
} from "./ProviderSetup";

const ACCESS_TOKEN_ID = "mp-access-token";
const PUBLIC_KEY_ID = "mp-public-key";
const WEBHOOK_SECRET_ID = "mp-webhook-secret";
const BASE_URL_ID = "mp-base-url";
const MANUAL_SECTION = "manual-advanced";

function isValidHttpUrl(value: string): boolean {
  try {
    const url = new URL(value.trim());
    return url.protocol === "http:" || url.protocol === "https:";
  } catch {
    return false;
  }
}

/** This server's own public address, which is what the field asks for. */
function defaultBaseUrl(): string {
  try {
    return new URL(providerWebhookUrl("mercadopago")).origin;
  } catch {
    return "";
  }
}

const COUNTRY_LABEL_KEYS: Record<string, string> = {
  AR: "argentina",
  BR: "brazil",
  CL: "chile",
  CO: "colombia",
  MX: "mexico",
  PE: "peru",
  UY: "uruguay",
};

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

interface MercadoPagoConfigProps {
  plugin: Plugin;
  config: Record<string, any>;
  onConfigChange: (config: Record<string, any>) => void;
  onSave: () => void;
  onCancel: () => void;
  /** The plugin was switched off; close the editor and reload the list. */
  onDisconnected?: () => void;
  businessId?: string;
  /** The venue's ISO country, used until the form has one of its own. */
  businessCountry?: string;
  /** False when this server has no Mercado Pago app; undefined when unknown. */
  connectAvailable?: boolean;
  /** Test seam for same-window OAuth redirect (defaults to location.assign). */
  navigateTo?: (url: string) => void;
}

const mercadoPanelClass =
  "rounded-2xl border border-warm-200/80 bg-white/90 p-5 shadow-sm shadow-warm-900/5 sm:p-6";
const mercadoSectionTitleClass =
  "font-title text-base font-semibold tracking-0 text-ink-950";
const mercadoCopyClass = "text-sm leading-6 text-ink-600";
const mercadoValidClass = "text-xs font-medium text-emerald-700";

export default function MercadoPagoConfig({
  plugin,
  config,
  onConfigChange,
  onSave,
  onCancel,
  onDisconnected,
  businessId,
  businessCountry,
  connectAvailable,
  navigateTo,
}: MercadoPagoConfigProps) {
  const { locale } = useSimpleLocale();
  const {
    isOpen: isDisconnectOpen,
    onOpen: onDisconnectOpen,
    onClose: onDisconnectClose,
  } = useDisclosure();
  useBackToClose(isDisconnectOpen, onDisconnectClose);

  const t = useCallback(
    (key: string): string => {
      const fullKey = `businessDashboard.dashboard.pluginManager.config.mercadopago.${key}`;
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

  // Fill in what the server and the venue already tell us.
  const initialForm = useCallback(
    (saved: Record<string, any>) =>
      buildMercadoPagoInitialConfig({
        ...saved,
        base_url: saved.base_url || defaultBaseUrl(),
        country:
          saved.country ||
          mercadoPagoCountryCode(businessCountry),
      }),
    [businessCountry],
  );
  const [formData, setFormData] = useState(() => initialForm(config));
  const [savedPublicKey] = useState(() => config.public_key || "");
  const [savedConnection] = useState(() => {
    const saved = buildMercadoPagoInitialConfig(config);
    return {
      access_token: saved.access_token,
      connection_mode: saved.connection_mode,
      refresh_token: saved.refresh_token,
      oauth_status: saved.oauth_status,
      token_expires_at: saved.token_expires_at,
      mp_user_id: saved.mp_user_id,
    };
  });
  const [isConnecting, setIsConnecting] = useState(false);
  const [isTesting, setIsTesting] = useState(false);
  const [isDisconnecting, setIsDisconnecting] = useState(false);
  const [testMessage, setTestMessage] = useState<string | null>(null);
  const [connectRefused, setConnectRefused] = useState(false);
  const canConnect = connectAvailable !== false && !connectRefused;
  const [manualOpen, setManualOpen] = useState(false);
  const fieldToFocus = useRef<string | null>(null);

  // Once the address has been edited, an empty one stays empty.
  const baseUrlEdited = useRef(false);

  useEffect(() => {
    const next = initialForm(config);
    setFormData(
      baseUrlEdited.current
        ? { ...next, base_url: config.base_url ?? "" }
        : next,
    );
  }, [config, initialForm]);

  // The field only exists once its section has rendered open.
  useEffect(() => {
    if (!manualOpen || !fieldToFocus.current) return;
    focusField(fieldToFocus.current);
    fieldToFocus.current = null;
  }, [manualOpen]);

  const connectionMode = String(formData.connection_mode || "").toLowerCase();
  const oauthStatus = String(formData.oauth_status || "").toLowerCase();
  const isOAuthConnected = connectionMode === "oauth";
  const needsReauth =
    isOAuthConnected && oauthStatus === "reauth_required";

  const handleInputChange = (field: string, value: any) => {
    if (field === "base_url") baseUrlEdited.current = true;
    const newFormData = { ...formData, [field]: value };
    if (
      field === "access_token" &&
      String(savedConnection.connection_mode).toLowerCase() === "oauth"
    ) {
      // Pasting a token replaces the connection. Emptying the field or typing
      // the saved value again brings it back.
      const pasted =
        Boolean(value) &&
        !isMaskedSecret(value) &&
        value !== savedConnection.access_token;
      Object.assign(
        newFormData,
        pasted
          ? {
              connection_mode: "manual",
              refresh_token: "",
              oauth_status: "",
              token_expires_at: "",
              mp_user_id: "",
            }
          : { ...savedConnection, access_token: value },
      );
    }
    setFormData(newFormData);
    onConfigChange(newFormData);
  };

  const validateMercadoPagoCredential = (credential: string) => {
    if (!credential) return null;
    return credential.startsWith("APP_USR-") && credential.length > 20;
  };

  // Display-level format validity (mask sentinel is treated as "already valid"
  // so a reconfigure of an enabled plugin doesn't render a false error).
  const accessTokenValid = isMaskedSecret(formData.access_token)
    ? true
    : validateMercadoPagoCredential(formData.access_token);
  const publicKeyValid = validateMercadoPagoCredential(formData.public_key);
  const baseUrlValid = formData.base_url
    ? isValidHttpUrl(formData.base_url)
    : null;

  // The server drops the saved webhook secret when both keys change, because it
  // belongs to the previous account.
  const needsNewWebhookSecret =
    Boolean(savedPublicKey) &&
    Boolean(formData.public_key) &&
    formData.public_key !== savedPublicKey &&
    Boolean(formData.access_token) &&
    !isMaskedSecret(formData.access_token) &&
    isMaskedSecret(formData.webhook_secret);

  const credentialsValid = {
    accessToken: isSecretSatisfied(
      formData.access_token,
      validateMercadoPagoCredential,
    ),
    publicKey: publicKeyValid === true,
    webhookSecret:
      !needsNewWebhookSecret &&
      isSecretSatisfied(formData.webhook_secret, (v) => v.trim().length > 0),
    baseUrl: baseUrlValid === true,
  };

  const accessTokenFormatError = hasSecretFormatError(
    formData.access_token,
    validateMercadoPagoCredential,
  );

  // OAuth mode only needs a satisfied access token (masked or fresh). Manual
  // mode still requires the full credential set.
  const usesConnect = isOAuthConnected && !needsReauth;
  const blockers = formBlockers([
    {
      id: ACCESS_TOKEN_ID,
      label: t("accessToken"),
      value: formData.access_token,
      ok: credentialsValid.accessToken,
    },
    ...(isOAuthConnected
      ? []
      : [
          {
            id: PUBLIC_KEY_ID,
            label: t("publicKey"),
            value: formData.public_key,
            ok: credentialsValid.publicKey,
          },
          {
            id: WEBHOOK_SECRET_ID,
            label: t("webhookSecret"),
            value: formData.webhook_secret,
            ok: credentialsValid.webhookSecret,
          },
          {
            id: BASE_URL_ID,
            label: t("baseUrl"),
            value: formData.base_url,
            ok: credentialsValid.baseUrl,
          },
        ]),
  ]);

  const goToField = (id: string) => {
    if (manualOpen || !canConnect) {
      focusField(id);
      return;
    }
    fieldToFocus.current = id;
    setManualOpen(true);
  };

  const countryLabel = useMemo(() => {
    const code = String(formData.country || "AR").toUpperCase();
    const labelKey = COUNTRY_LABEL_KEYS[code];
    return labelKey ? t(`countries.${labelKey}`) : code;
  }, [formData.country, t]);

  const handleConnectOAuth = async () => {
    if (!businessId) {
      toast.error(t("businessMissing"));
      return;
    }
    setIsConnecting(true);
    try {
      const { authorization_url } =
        await businessPluginAPI.startMercadoPagoOAuth(businessId);
      if (!authorization_url) {
        // 200 with no URL: nothing to navigate to, so the button has to come
        // back — leaving it spinning strands the operator on a dead control.
        toast.error(t("oauthStartError"));
        setIsConnecting(false);
        return;
      }
      // Same-window redirect into Mercado Pago's OAuth consent screen.
      const go =
        navigateTo ??
        ((url: string) => {
          window.location.assign(url);
        });
      go(authorization_url);
    } catch (error) {
      if (isConnectNotConfigured(error)) {
        setConnectRefused(true);
      } else {
        toast.error(t("oauthStartError"));
      }
      setIsConnecting(false);
    }
  };

  const handleTestConnection = async () => {
    if (!businessId) {
      toast.error(t("businessMissing"));
      return;
    }
    setIsTesting(true);
    setTestMessage(null);
    try {
      const result = await businessPluginAPI.testPluginConnection(
        businessId,
        PLUGIN.mercadopago,
      );
      if (result.ok) {
        setTestMessage(result.message || t("connectionPassed"));
        toast.success(result.message || t("connectionPassed"));
      } else {
        setTestMessage(result.message || t("connectionFailed"));
        toast.error(result.message || t("connectionFailed"));
      }
    } catch {
      setTestMessage(t("connectionFailed"));
      toast.error(t("connectionFailed"));
    } finally {
      setIsTesting(false);
    }
  };

  const handleDisconnect = async () => {
    if (!businessId) {
      toast.error(t("businessMissing"));
      return;
    }
    setIsDisconnecting(true);
    try {
      await businessPluginAPI.disablePlugin(businessId, plugin.id);
      toast.success(t("disconnectSuccess"));
      onDisconnectClose();
      (onDisconnected ?? onCancel)();
    } catch {
      toast.error(t("disconnectError"));
    } finally {
      setIsDisconnecting(false);
    }
  };

  // flex + gap, not space-y: space-y overrides the top margin NextUI gives a field
  // with an outside label, and the label lands on the line above.
  const renderManualCredentialsForm = () => (
    <div className="flex flex-col gap-4">
      <Input
        id={ACCESS_TOKEN_ID}
        autoComplete="off"
        type="password"
        label={
          <>
            {t("accessToken")} <span className="text-rose-500">*</span>
          </>
        }
        aria-label={t("accessToken")}
        placeholder={t("accessTokenPlaceholder")}
        value={formData.access_token}
        onValueChange={(value) => handleInputChange("access_token", value)}
        variant="bordered"
        labelPlacement="outside"
        isInvalid={accessTokenFormatError}
        errorMessage={
          accessTokenFormatError ? t("invalidAccessTokenFormat") : undefined
        }
        description={
          isMaskedSecret(formData.access_token) ? (
            t("secretSavedHint")
          ) : accessTokenValid === true ? (
            <span
              className={`inline-flex items-center gap-1 ${mercadoValidClass}`}
            >
              <CircleCheck className="h-3 w-3 text-emerald-600" />
              {t("validFormat")}
            </span>
          ) : undefined
        }
      />

      <Input
        id={PUBLIC_KEY_ID}
        autoComplete="off"
        label={
          <>
            {t("publicKey")} <span className="text-rose-500">*</span>
          </>
        }
        aria-label={t("publicKey")}
        placeholder={t("publicKeyPlaceholder")}
        value={formData.public_key}
        onValueChange={(value) => handleInputChange("public_key", value)}
        variant="bordered"
        labelPlacement="outside"
        isInvalid={!!formData.public_key && !credentialsValid.publicKey}
        errorMessage={
          formData.public_key && !credentialsValid.publicKey
            ? t("invalidPublicKeyFormat")
            : undefined
        }
        description={
          credentialsValid.publicKey ? (
            <span
              className={`inline-flex items-center gap-1 ${mercadoValidClass}`}
            >
              <CircleCheck className="h-3 w-3 text-emerald-600" />
              {t("validFormat")}
            </span>
          ) : undefined
        }
      />

      <div className="rounded-2xl border border-warm-200 bg-warm-50/70 p-3 text-xs text-ink-700">
        <p className="mb-1 font-medium">{t("howToGetCredentials")}:</p>
        <ol className="list-inside list-decimal space-y-1">
          <li>
            {t("goToDeveloperPanel")}{" "}
            <Link
              href="https://www.mercadopago.com/developers/panel"
              target="_blank"
              rel="noopener noreferrer"
              size="sm"
            >
              MercadoPago Developer Panel
            </Link>
          </li>
          <li>{t("navigateToCredentials")}</li>
          <li>{t("copyCredentials")}</li>
          <li>{t("useTestCredentials")}</li>
        </ol>
      </div>

      <WebhookAddress
        provider="mercadopago"
        hint={t("webhookUrlHint")}
        testId="mp-webhook-url"
      />

      <Input
        id={WEBHOOK_SECRET_ID}
        autoComplete="off"
        type="password"
        label={
          <>
            {t("webhookSecret")} <span className="text-rose-500">*</span>
          </>
        }
        aria-label={t("webhookSecret")}
        placeholder={t("webhookSecretPlaceholder")}
        value={formData.webhook_secret}
        onValueChange={(value) => handleInputChange("webhook_secret", value)}
        variant="bordered"
        labelPlacement="outside"
        isInvalid={needsNewWebhookSecret}
        errorMessage={
          needsNewWebhookSecret ? t("webhookSecretAccountChanged") : undefined
        }
        description={
          isMaskedSecret(formData.webhook_secret)
            ? t("secretSavedHint")
            : t("webhookSecretDescription")
        }
      />

      <Input
        id={BASE_URL_ID}
        autoComplete="off"
        type="url"
        label={
          <>
            {t("baseUrl")} <span className="text-rose-500">*</span>
          </>
        }
        aria-label={t("baseUrl")}
        placeholder={t("baseUrlPlaceholder")}
        value={formData.base_url}
        onValueChange={(value) => handleInputChange("base_url", value)}
        variant="bordered"
        labelPlacement="outside"
        isInvalid={baseUrlValid === false}
        errorMessage={baseUrlValid === false ? t("baseUrlInvalid") : undefined}
        description={t("baseUrlDescription")}
      />
    </div>
  );

  return (
    <ProviderForm>
      {/* Header */}
      <div className="flex items-center gap-3">
        <div className="flex h-11 w-11 shrink-0 items-center justify-center rounded-2xl border border-warm-200 bg-white shadow-sm">
          <Image
            src="/images/plugins/mercadopago.png"
            alt="MercadoPago"
            width={24}
            height={24}
            className="rounded"
          />
        </div>
        <div>
          <h3 className="font-title text-lg font-semibold text-ink-950">
            {t("title")}
          </h3>
          <p className={mercadoCopyClass}>{t("description")}</p>
          {businessCountry && !isMercadoPagoCountry(businessCountry) ? (
            <p role="note" className="mt-1 text-sm leading-6 text-amber-800">
              {t("notInYourCountry")}
            </p>
          ) : null}
        </div>
      </div>

      {/* Connection Status — OAuth primary path */}
      <div className={mercadoPanelClass}>
        <div className="mb-4 flex items-center justify-between">
          <h4 className={mercadoSectionTitleClass}>
            {tCommon("connectionStatus")}
          </h4>
          {needsReauth ? (
            <Chip
              color="warning"
              variant="flat"
              startContent={<CircleAlert className="h-3.5 w-3.5" />}
            >
              {t("reauthRequired")}
            </Chip>
          ) : isOAuthConnected ? (
            <Chip
              color="success"
              variant="flat"
              startContent={<CircleCheck className="h-3.5 w-3.5" />}
            >
              {t("connectedChip")}
            </Chip>
          ) : (
            <Chip
              variant="flat"
              className="border border-warm-200 bg-warm-50 text-ink-700"
              startContent={<CircleAlert className="h-3.5 w-3.5" />}
            >
              {tCommon("notConnected")}
            </Chip>
          )}
        </div>

        {needsReauth ? (
          <div className="space-y-4">
            <div className="rounded-2xl border border-amber-200 bg-amber-50/80 p-3 text-sm text-amber-900">
              <p className="font-medium">{t("reauthBannerTitle")}</p>
              <p className="mt-1 text-amber-800/90">{t("reauthBannerBody")}</p>
            </div>
            {canConnect ? null : <ConnectUnavailableNote />}
            <div className="flex flex-wrap gap-2">
              {canConnect ? (
                <Button
                  color="primary"
                  className="min-h-11 bg-brand text-white"
                  onPress={() => void handleConnectOAuth()}
                  isLoading={isConnecting}
                  startContent={!isConnecting ? <Link2 size={16} /> : undefined}
                >
                  {t("reconnect")}
                </Button>
              ) : null}
              <Button
                variant="flat"
                color="danger"
                onPress={onDisconnectOpen}
                startContent={<Unlink size={16} />}
              >
                {t("disconnect")}
              </Button>
            </div>
          </div>
        ) : isOAuthConnected ? (
          <div className="space-y-4">
            <div className="space-y-1 text-sm text-ink-700">
              {formData.mp_user_id ? (
                <p>
                  <span className="font-medium text-ink-900">
                    {t("accountId")}:
                  </span>{" "}
                  {String(formData.mp_user_id)}
                </p>
              ) : null}
              <p>
                <span className="font-medium text-ink-900">{t("country")}:</span>{" "}
                {countryLabel}
              </p>
              <p>
                <span className="font-medium text-ink-900">{t("mode")}:</span>{" "}
                {formData.live_mode ? t("productionMode") : t("testMode")}
              </p>
            </div>
            {testMessage ? (
              <p className="text-xs text-ink-600">{testMessage}</p>
            ) : null}
            <div className="flex flex-wrap gap-2">
              <Button
                variant="bordered"
                color="primary"
                onPress={() => void handleTestConnection()}
                isLoading={isTesting}
              >
                {isTesting ? t("testingConnection") : tCommon("testConnection")}
              </Button>
              <Button
                variant="flat"
                color="danger"
                onPress={onDisconnectOpen}
                startContent={<Unlink size={16} />}
              >
                {t("disconnect")}
              </Button>
            </div>
          </div>
        ) : !canConnect ? (
          <ConnectUnavailableNote />
        ) : (
          <div className="space-y-4">
            <p className={mercadoCopyClass}>{t("connectAccountMessage")}</p>
            <Button
              color="primary"
              size="lg"
              className="bg-brand font-semibold text-white shadow-sm"
              onPress={() => void handleConnectOAuth()}
              isLoading={isConnecting}
              startContent={!isConnecting ? <Link2 size={18} /> : undefined}
            >
              {t("connectWithMercadoPago")}
            </Button>
          </div>
        )}
      </div>

      {/* Manual credentials — demoted to advanced accordion when not using OAuth
          as the primary connected path. Still available for connected OAuth
          operators who need to tweak installments below. */}
      {usesConnect ? null : !canConnect ? (
        <div className={mercadoPanelClass}>
          <h4 className={`${mercadoSectionTitleClass} mb-4`}>
            {t("apiCredentials")}
          </h4>
          {renderManualCredentialsForm()}
        </div>
      ) : (
        <Accordion
          variant="bordered"
          className="px-0"
          selectedKeys={manualOpen ? [MANUAL_SECTION] : []}
          onSelectionChange={(keys) =>
            setManualOpen(keys === "all" || keys.has(MANUAL_SECTION))
          }
        >
          <AccordionItem
            key={MANUAL_SECTION}
            aria-label={t("manualAdvanced")}
            title={
              <div className="flex items-center gap-2">
                <Settings size={16} className="text-brand" />
                <span>{t("manualAdvanced")}</span>
              </div>
            }
          >
            <div className="space-y-4 pb-2">
              <p className="text-xs text-ink-600">{t("manualAdvancedHint")}</p>
              {renderManualCredentialsForm()}
            </div>
          </AccordionItem>
        </Accordion>
      )}

      {/* MercadoPago Configuration (installments / country) */}
      <div className={mercadoPanelClass}>
        <h4 className={`${mercadoSectionTitleClass} mb-4`}>
          {t("apiConfiguration")}
        </h4>
        <div className="flex flex-col gap-4">
          <LabelledSelect
            label={
              <>
                {t("country")}{" "}
                <span className="text-rose-500" aria-hidden="true">
                  *
                </span>
              </>
            }
            selectedKeys={[formData.country || "AR"]}
            onSelectionChange={(keys) => {
              const next = Array.from(keys)[0] as string | undefined;
              if (next) handleInputChange("country", next);
            }}
            variant="bordered"
            labelPlacement="outside"
            description={t("selectOperatingCountry")}
          >
            {MERCADO_PAGO_COUNTRIES.map((code) => {
              const label = t(`countries.${COUNTRY_LABEL_KEYS[code]}`);
              return (
                <SelectItem key={code} textValue={label}>
                  {label}
                </SelectItem>
              );
            })}
          </LabelledSelect>

          <div className="space-y-2">
            <Slider
              label={`${t("maximumInstallments")}: ${formData.installments}`}
              aria-label={t("maximumInstallments")}
              minValue={1}
              maxValue={24}
              step={1}
              value={Number(formData.installments) || 12}
              onChange={(value) =>
                handleInputChange(
                  "installments",
                  String(Array.isArray(value) ? value[0] : value),
                )
              }
              className="max-w-md"
            />
            <p className="text-xs text-ink-600">
              {t("installmentsDescription")} {formData.installments}{" "}
              {t("installments")}
            </p>
          </div>

          <Input
            label={t("externalPosId")}
            aria-label={t("externalPosId")}
            value={formData.mp_external_pos_id}
            onValueChange={(value) =>
              handleInputChange("mp_external_pos_id", value.trim())
            }
            variant="bordered"
            labelPlacement="outside"
            placeholder=" "
            description={t("externalPosIdHint")}
            className="max-w-md"
          />
        </div>
      </div>

      <div className="border-t border-warm-200/80" />

      <ProviderFormFooter
        blockers={blockers}
        quiet={canConnect && !formData.access_token && !formData.public_key}
        onSave={onSave}
        onCancel={onCancel}
        onGoToField={goToField}
      />

      <Modal isOpen={isDisconnectOpen} onClose={onDisconnectClose}>
        <ModalContent>
          <ModalHeader>{t("disconnect")}</ModalHeader>
          <ModalBody>
            <p className={mercadoCopyClass}>{t("disconnectConfirm")}</p>
          </ModalBody>
          <ModalFooter>
            <Button variant="light" onPress={onDisconnectClose}>
              {tCommon("cancel")}
            </Button>
            <Button
              color="danger"
              onPress={() => void handleDisconnect()}
              isLoading={isDisconnecting}
            >
              {t("disconnect")}
            </Button>
          </ModalFooter>
        </ModalContent>
      </Modal>
    </ProviderForm>
  );
}
