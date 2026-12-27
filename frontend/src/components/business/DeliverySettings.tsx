import React, { useState, useEffect, useCallback, useRef } from "react";
import Link from "next/link";
import { Card, CardBody } from "@nextui-org/react";
import { AlertCircle, Truck } from "lucide-react";
import { useToast } from "@/contexts/ToastContext";
import { useBusinessAccess } from "@/hooks/useBusinessAccess";
import { changedFields, keepNewerEdits, useDirtyForm } from "@/hooks/useDirtyForm";
import { useUnsavedChangesGuard } from "@/hooks/useUnsavedChangesGuard";
import {
  useSimpleLocale,
  getTranslation,
} from "@/i18n/SimpleTranslationProvider";
import DashboardLockedTabView from "./DashboardLockedTabView";
import DashboardTabShell from "./shared/DashboardTabShell";
import SaveBar from "./SaveBar";
import { EmptyState } from "@/components/ui/EmptyState";
import { PrimarySpinner } from "@/components/ui/spinners/PrimarySpinner";
import { DeliveryToggle } from "./DeliveryToggle";
import { buildDeliveryToggleSettings } from "@/utils/partnerFallbackToggles";
import {
  deliveryApi,
  DeliveryOrder,
  DeliverySettingsDto,
  UpdateDeliverySettingsInput,
} from "@/api/delivery";
import { asDollars } from "@/types/money";
import { ConfigurationSection } from "./delivery/ConfigurationSection";
import { deriveCurrencyPrefix } from "./delivery/currencyPrefix";
import {
  ZonesSection,
  ensureZoneClientKeys,
  reconcileZoneClientKeys,
} from "./delivery/ZonesSection";
import { HoursSection } from "./delivery/HoursSection";
import {
  arePartnerLinksComplete,
  MAX_PARTNER_LINKS,
} from "./ExternalPartnerLinksEditor";
import { partnerLinksBase } from "@/lib/partnerLinksBase";
import {
  addFailedSave,
  adoptCreatedZones,
  mergeZonesEditedWhileSaving,
  zoneChanges,
  zoneForServer,
} from "./delivery/settingsChanges";
import { PartnersSection } from "./delivery/PartnersSection";
import { DELIVERY_PROVIDER_CATALOG } from "@/constants/providerCatalog";
import { CustomerNoteSection } from "./delivery/CustomerNoteSection";
import { useDeliveryBusiness } from "./delivery/useDeliveryQueries";
import type { Locale } from "@/i18n/config";
import { surfaceBackendError } from "@/utils/localizedError";
import { captureClientError } from "@/lib/sentry/reporting";


interface DeliverySettingsProps {
  businessId: number;
  onSave?: (settings: DeliverySettingsDto) => void;
  // When this component is embedded inside DeliveryAdmin (the sub-tabs
  // shell), the page-level "Delivery" heading already renders one level
  // up — so we hide the duplicate header here. Standalone callers leave
  // this off and keep the in-component header.
  hideHeader?: boolean;
  // Reports a successful on/off toggle upward so embedding views (the
  // DeliveryAdmin header status chip) stay in sync without a remount.
  onDeliveryStatusChange?: (enabled: boolean) => void;
  // delivery:settings:write. Without it the settings are shown but cannot be
  // edited, switched on/off or saved.
  canEdit?: boolean;
  /** The weekly hours are loaded and no day is open. */
  openingHoursMissing?: boolean;
  /** Set when this user may edit the opening hours. */
  openingHoursHref?: string;
}

const defaultSettings: DeliverySettingsDto = {
  business_id: 0,
  delivery_enabled: false,
  in_house_delivery_enabled: false,
  third_party_enabled: false,
  payment_mode: "cash_on_delivery",
  online_payment_available: false,
  flat_delivery_fee: asDollars(0),
  free_delivery_minimum: asDollars(0),
  minimum_order_amount: asDollars(0),
  estimated_prep_time: 0,
  max_concurrent_deliveries: 0,
  delivery_hours_same_as_business: true,
  delivery_start_time: "",
  delivery_end_time: "",
  delivery_instructions: "",
  external_partner_links: [],
  zones: [],
  partner_fallback_available: false,
  estimated_delivery_minutes: 0,
};

/** Terminal delivery statuses — orders past these are no longer "in flight". */
const TERMINAL_DELIVERY_STATUSES: ReadonlySet<string> = new Set([
  "delivered",
  "cancelled",
  "failed",
]);

/**
 * Filters a delivery list down to in-flight (non-terminal) orders for the
 * payment-mode mismatch banner (DEL-OP-2 follow-up). Exported for tests.
 */
function filterInFlightDeliveries(
  deliveries: DeliveryOrder[],
): DeliveryOrder[] {
  return deliveries.filter((d) => !TERMINAL_DELIVERY_STATUSES.has(d.status));
}

/**
 * Pure helper that constructs the save payload from the local settings state:
 * only what differs from `saved`, so a window left open cannot undo a change
 * made in another one. Never delivery_enabled, which the on/off control saves.
 * Extracted so tests can import and exercise it directly rather than
 * duplicating the logic.
 *
 * `failed` is what saves that failed have sent: they may have arrived, so the
 * same fields go along again.
 */
export function buildDeliverySettingsPayload(
  settings: DeliverySettingsDto,
  saved?: DeliverySettingsDto | null,
  failed: UpdateDeliverySettingsInput = {},
): UpdateDeliverySettingsInput {
  // Strip read-only DTO fields so the update payload carries only settings.
  const {
    business_id: _businessID,
    online_payment_available: _onlineAvailable,
    live_order_count: _liveCount,
    partner_fallback_available: _partnerFallback,
    estimated_delivery_minutes: _estimatedMinutes,
    delivery_enabled: _deliveryEnabled,
    in_house_delivery_enabled: _inHouse,
    third_party_enabled: _thirdParty,
    zones,
    ...editableSettings
  }: Partial<DeliverySettingsDto> = saved
    ? changedFields(settings, saved, Object.keys(failed))
    : settings;
  const payload: UpdateDeliverySettingsInput = { ...editableSettings };
  // Zones and partner links go as changes to what was loaded: the server keeps
  // those added in another window, and sets the two delivery kinds itself.
  if (zones && saved) {
    Object.assign(payload, zoneChanges(zones, saved.zones, failed.zones));
  } else if (zones) {
    payload.zones = zones.map(zoneForServer);
    payload.in_house_delivery_enabled =
      settings.delivery_enabled && zones.some((z) => z.is_active);
  }
  if (editableSettings.external_partner_links) {
    if (saved) {
      payload.external_partner_links_base = partnerLinksBase(
        saved.external_partner_links,
        failed.external_partner_links,
      );
    } else {
      payload.third_party_enabled =
        settings.delivery_enabled &&
        editableSettings.external_partner_links.length > 0;
    }
  }
  // DEL-OP-2: the GET DTO carries the RESOLVED payment mode — the backend maps
  // a stored 'online' preference to 'cash_on_delivery' whenever online payments
  // are unavailable (plugin disabled, no settlement address, …). Round-tripping
  // that resolved value would silently overwrite the operator's stored 'online'
  // preference. While online payments are unavailable the 'online' radio is
  // disabled, so the field cannot be meaningfully edited — omit it and leave
  // the stored preference untouched.
  if (!settings.online_payment_available) {
    delete payload.payment_mode;
  }
  return payload;
}

export function mergeSavedDeliverySettings(
  sent: DeliverySettingsDto,
  current: DeliverySettingsDto,
  saved: DeliverySettingsDto,
): DeliverySettingsDto {
  const next = keepNewerEdits(sent, current, saved);
  if (next.zones === saved.zones) return next;
  return {
    ...next,
    zones: mergeZonesEditedWhileSaving(sent.zones, next.zones, saved.zones),
  };
}

/**
 * Resolves a delivery-settings save error for operator toasts.
 * Prefers structured `code` → apiErrors catalog when locale is provided;
 * otherwise surfaces the backend English `error` string (DEL-OP-3).
 * Exported for tests.
 */
export function deliverySaveErrorMessage(
  err: unknown,
  fallback: string,
  locale?: string,
): string {
  // Wave C / L3-36: shared operator surface (catalog → CO-1 detail → generic).
  return surfaceBackendError(err, (locale || "en") as Locale, fallback);
}

export default function DeliverySettings({
  businessId,
  onSave,
  hideHeader = false,
  onDeliveryStatusChange,
  canEdit = true,
  openingHoursMissing = false,
  openingHoursHref,
}: DeliverySettingsProps) {
  const { showSuccess, showError } = useToast();
  const { hasAccess, loading: accessLoading } = useBusinessAccess(businessId);
  const { locale: currentLocale } = useSimpleLocale();

  const tString = useCallback(
    (key: string, params?: Record<string, string | number>): string => {
      const result = getTranslation(`deliverySettings.${key}`, currentLocale);
      let value = Array.isArray(result) ? result[0] || key : (result as string);
      if (typeof value !== "string") return key;
      if (params) {
        for (const [k, v] of Object.entries(params)) {
          value = value.replace(`{${k}}`, String(v));
        }
      }
      return value;
    },
    [currentLocale],
  );

  const [settings, setSettings] = useState<DeliverySettingsDto>(defaultSettings);
  const [isLoading, setIsLoading] = useState(false);
  const [isSaving, setIsSaving] = useState(false);
  const [configMoneyInvalid, setConfigMoneyInvalid] = useState(false);
  const [zoneMoneyInvalid, setZoneMoneyInvalid] = useState(false);
  const [showLinkErrors, setShowLinkErrors] = useState(false);
  // Until a load succeeds `settings` holds the defaults, which read as
  // "delivery is off". Never render those as the venue's real state.
  const [loadError, setLoadError] = useState(false);
  const onStatusChangeRef = useRef(onDeliveryStatusChange);
  useEffect(() => {
    onStatusChangeRef.current = onDeliveryStatusChange;
  }, [onDeliveryStatusChange]);
  // Deep-compare against the last loaded/saved snapshot (not a sticky
  // "I touched a field" flag) so reverting an edit clears dirty.
  const { dirty: hasChanges, markClean } = useDirtyForm(settings);
  const savedSettingsRef = useRef<DeliverySettingsDto | null>(null);
  // What failed saves have sent, for the next one.
  const failedRef = useRef<UpdateDeliverySettingsInput>({});

  // H2a: prompt before leaving (tab close / reload / in-app tab switch) while
  // there are unsaved delivery-settings edits.
  useUnsavedChangesGuard(hasChanges, "delivery-settings");
  // Shared React Query business read (currency) — same key as Dispatch/Performance.
  const { data: business } = useDeliveryBusiness(businessId);
  const businessCurrency = business?.default_currency || "USD";
  // In-flight orders feed the ConfigurationSection payment-mode mismatch
  // banner (orders whose stored creation-time mode differs from the current
  // setting). Best-effort: a fetch failure (e.g. a role without dispatch
  // read) just leaves the banner off. Limited to the most recent 100 rows
  // (surfaced honestly in the banner copy).
  const [inFlightOrders, setInFlightOrders] = useState<DeliveryOrder[]>([]);

  useEffect(() => {
    let cancelled = false;
    if (!businessId) return;
    deliveryApi
      .getBusinessDeliveries(businessId, { limit: 100 })
      .then((res) => {
        if (cancelled) return;
        setInFlightOrders(filterInFlightDeliveries(res.deliveries ?? []));
      })
      .catch(() => {
        // Best-effort — mismatch banner simply stays hidden.
      });
    return () => {
      cancelled = true;
    };
  }, [businessId]);

  const loadDeliveryData = useCallback(async () => {
    try {
      setIsLoading(true);
      const res = await deliveryApi.getDeliverySettings(businessId);
      const next: DeliverySettingsDto = {
        ...defaultSettings,
        ...res,
        external_partner_links: res.external_partner_links || [],
        // L3-38: stamp client-only identities so the zone editor keys off
        // something stable rather than server ids that shift on save.
        zones: ensureZoneClientKeys(res.zones || []),
      };
      setSettings(next);
      markClean(next);
      savedSettingsRef.current = next;
      failedRef.current = {};
      setLoadError(false);
      onStatusChangeRef.current?.(next.delivery_enabled);
    } catch (err) {
      setLoadError(true);
      // The toast stays generic — an operator should not be shown a stack
      // trace. But the cause must not be discarded: a 500 and a TypeError
      // thrown by our own zone normalization look identical from here, and a
      // bare `catch {}` means nobody ever learns which one ran.
      captureClientError({
        error: err as Error | string,
        component: "DeliverySettings",
        functionName: "loadDeliveryData",
        additionalInfo: { businessId },
      });
      showError(tString("focused.toasts.loadError"));
    } finally {
      setIsLoading(false);
    }
  }, [businessId, showError, tString, markClean]);

  useEffect(() => {
    if (businessId) {
      loadDeliveryData().catch((err) =>
        console.error("loadDeliveryData failed:", err),
      );
    }
  }, [businessId, loadDeliveryData]);

  const updateSetting = <K extends keyof DeliverySettingsDto>(
    key: K,
    value: DeliverySettingsDto[K],
  ) => {
    setSettings((prev) => ({ ...prev, [key]: value }));
  };

  const handleSave = async () => {
    if (configMoneyInvalid || zoneMoneyInvalid) {
      showError(tString("focused.configuration.invalidMoney"));
      return;
    }
    if (settings.external_partner_links.length > MAX_PARTNER_LINKS) {
      showError(
        tString("focused.providers.maxReached").replace(
          "{max}",
          String(MAX_PARTNER_LINKS),
        ),
      );
      return;
    }
    if (
      !arePartnerLinksComplete(
        settings.external_partner_links,
        DELIVERY_PROVIDER_CATALOG,
      )
    ) {
      setShowLinkErrors(true);
      showError(tString("focused.providers.incomplete"));
      return;
    }
    setShowLinkErrors(false);
    let payload: UpdateDeliverySettingsInput = {};
    try {
      setIsSaving(true);
      let sent = settings;
      const failed = failedRef.current;
      if (failed.zones?.some((z) => !z.id) && savedSettingsRef.current) {
        // A failed save may have created its new zones all the same. Take over
        // their ids, or they would be created again.
        const stored = await deliveryApi.getDeliverySettings(businessId);
        const adopted = adoptCreatedZones(
          settings.zones,
          savedSettingsRef.current.zones,
          failed.zones,
          stored.zones || [],
        );
        sent = { ...settings, zones: adopted.zones };
        savedSettingsRef.current = {
          ...savedSettingsRef.current,
          zones: adopted.saved,
        };
      }
      payload = buildDeliverySettingsPayload(
        sent,
        savedSettingsRef.current,
        failed,
      );
      const saved = await deliveryApi.updateDeliverySettings(businessId, payload);
      // L3-38: the response is re-sorted and brand-new zones only get their
      // real id here — carry the client keys over so the card the operator was
      // editing stays open and does not swap contents.
      const next: DeliverySettingsDto = {
        ...saved,
        zones: reconcileZoneClientKeys(sent.zones, saved.zones || []),
      };
      setSettings((current) => mergeSavedDeliverySettings(settings, current, next));
      markClean(next);
      savedSettingsRef.current = next;
      failedRef.current = {};
      // Delivery may have been switched on or off elsewhere meanwhile.
      onStatusChangeRef.current?.(next.delivery_enabled);
      onSave?.(next);
      showSuccess(tString("focused.toasts.saved"));
    } catch (err) {
      failedRef.current = addFailedSave(failedRef.current, payload);
      // Surface the backend's specific validation message (zone priority /
      // name / boundaries) instead of a generic failure (DEL-OP-3).
      showError(
        deliverySaveErrorMessage(
          err,
          tString("focused.toasts.saveError"),
          currentLocale,
        ),
      );
    } finally {
      setIsSaving(false);
    }
  };

  const handleToggleStatusChange = (enabled: boolean) => {
    // The toggle has already saved these fields. Move the clean baseline with
    // them, so only the operator's own edits count as unsaved.
    const saved = savedSettingsRef.current ?? settings;
    const toggled = buildDeliveryToggleSettings({ ...saved }, enabled);
    const flags = {
      delivery_enabled: toggled.delivery_enabled,
      in_house_delivery_enabled: toggled.in_house_delivery_enabled ?? false,
      third_party_enabled: toggled.third_party_enabled ?? false,
    };
    const nextSaved = { ...saved, ...flags };
    savedSettingsRef.current = nextSaved;
    setSettings((prev) => ({ ...prev, ...flags }));
    markClean(nextSaved);
    onDeliveryStatusChange?.(enabled);
  };

  const showLoading = isLoading || accessLoading;

  // Content slot only — the shell owns the centered canvas and keeps the
  // header mounted while this loads (S-9).
  const loadingView = (
    <div className="flex justify-center items-center py-16">
      <PrimarySpinner />
    </div>
  );

  const lockedView = (
    <DashboardLockedTabView
      title={tString("focused.locked.title")}
      subtitle={tString("focused.locked.subtitle")}
      businessId={businessId}
    />
  );

  // Embedded inside DeliveryAdmin: the parent DashboardTabShell already owns
  // the page header + max-width container, so loading/locked render as
  // content-level states within the parent's tabpanel.
  if (hideHeader) {
    if (showLoading) return loadingView;
    if (!hasAccess) return lockedView;
  }

  const partnerCount = settings.external_partner_links.length;
  const zoneCount = settings.zones.filter((z) => z.is_active).length;

  // The delivery form body. Reused by both the standalone (own shell) and the
  // embedded (parent shell) render paths.
  const body = loadError ? (
    <EmptyState
      panel
      compact
      icon={AlertCircle}
      title={tString("focused.toasts.loadError")}
      subtitle={tString("focused.loadErrorHint")}
      actionLabel={tString("dispatch.retry")}
      onAction={() => void loadDeliveryData()}
      data-testid="delivery-settings-load-error"
    />
  ) : !canEdit && !settings.delivery_enabled ? (
    <EmptyState
      panel
      compact
      icon={Truck}
      title={tString("focused.status.off")}
      subtitle={tString("focused.readOnly")}
      data-testid="delivery-settings-off-read-only"
    />
  ) : (
    <>
      {!canEdit && (
        <p
          role="note"
          className="rounded-xl border border-warm-200 bg-warm-50 px-4 py-3 text-sm text-ink-700"
        >
          {tString("focused.readOnly")}
        </p>
      )}
      {!settings.delivery_enabled ? (
        <DeliveryToggle
          businessId={businessId}
          variant="card"
          enabled={settings.delivery_enabled}
          onStatusChange={handleToggleStatusChange}
        />
      ) : (
        // A disabled fieldset disables every control inside it.
        <fieldset
          disabled={!canEdit}
          className="m-0 min-w-0 space-y-6 border-0 p-0"
        >
          {openingHoursMissing && settings.delivery_hours_same_as_business ? (
            <div
              data-testid="delivery-hours-hint"
              className="rounded-2xl border border-amber-200 bg-amber-50 px-4 py-3 text-sm leading-5 text-amber-900"
            >
              <p>{tString("focused.hours.openingHoursMissing")}</p>
              {openingHoursHref ? (
                <Link
                  href={openingHoursHref}
                  className="mt-1 inline-block font-semibold underline underline-offset-2"
                >
                  {tString("focused.hours.openingHoursLink")}
                </Link>
              ) : null}
            </div>
          ) : null}

          {/* Status card + toggle button */}
          <Card>
            <CardBody className="flex flex-col gap-4 md:flex-row md:items-center md:justify-between">
              <div className="flex items-start gap-3">
                <div className="w-10 h-10 rounded-xl bg-emerald-50 border border-emerald-100 flex items-center justify-center flex-shrink-0">
                  <Truck className="w-5 h-5 text-emerald-700" />
                </div>
                <div>
                  <p className="font-medium text-ink-900">
                    {tString("focused.status.onTitle")}
                  </p>
                  <p className="text-sm text-ink-700">
                    {zoneCount > 0
                      ? zoneCount === 1
                        ? tString("focused.status.activeZones", { count: zoneCount })
                        : tString("focused.status.activeZonesPlural", { count: zoneCount })
                      : partnerCount === 0
                        ? tString(
                            settings.zones.length > 0
                              ? "focused.status.turnOnZoneHint"
                              : "focused.status.addProviderHint",
                          )
                        : partnerCount === 1
                          ? tString("focused.status.showingProviders", {
                              count: partnerCount,
                            })
                          : tString("focused.status.showingProvidersPlural", {
                              count: partnerCount,
                            })}
                  </p>
                </div>
              </div>
              {canEdit && (
                <DeliveryToggle
                  businessId={businessId}
                  variant="button"
                  enabled={settings.delivery_enabled}
                  onStatusChange={handleToggleStatusChange}
                />
              )}
            </CardBody>
          </Card>

          <ConfigurationSection
            settings={settings}
            onChange={updateSetting}
            tString={tString}
            currency={businessCurrency}
            inFlightOrders={inFlightOrders}
            onMoneyInvalidChange={setConfigMoneyInvalid}
          />

          <ZonesSection
            zones={settings.zones}
            onChange={(zones) => updateSetting("zones", zones)}
            tString={tString}
            currencyPrefix={deriveCurrencyPrefix(businessCurrency, "symbol")}
            currency={businessCurrency}
            onMoneyInvalidChange={setZoneMoneyInvalid}
          />

          <HoursSection
            settings={settings}
            onChange={updateSetting}
            tString={tString}
          />

          <PartnersSection
            businessId={businessId}
            links={settings.external_partner_links}
            onChange={(links) => updateSetting("external_partner_links", links)}
            showErrors={showLinkErrors}
            tString={tString}
          />

          <CustomerNoteSection
            settings={settings}
            onChange={(value) => updateSetting("delivery_instructions", value)}
            tString={(key) => tString(`focused.${key}`)}
          />
        </fieldset>
      )}

      {/* Shared sticky save bar */}
      {settings.delivery_enabled && canEdit && (
        <SaveBar
          mode="button"
          isSaving={isSaving}
          dirty={hasChanges}
          onSave={handleSave}
          labels={{
            save: tString("focused.save.button"),
            saving: tString("focused.save.saving"),
            unsaved: tString("focused.save.unsavedChanges"),
            auto: tString("focused.save.allSaved"),
            clean: tString("focused.save.allSaved"),
          }}
        />
      )}
    </>
  );

  // Embedded: render the body directly into the parent DeliveryAdmin shell's
  // tabpanel (no nested shell/header/container).
  if (hideHeader) {
    return <div className="space-y-6">{body}</div>;
  }

  // Standalone: own the shared tab shell so the title size/layout matches
  // sibling settings tabs. Loading/locked resolve through the shell so the
  // header never disappears.
  return (
    <DashboardTabShell
      loading={showLoading ? loadingView : null}
      locked={!showLoading && !hasAccess ? lockedView : null}
      header={{
        title: tString("focused.headerTitle"),
        subtitle: tString("focused.headerDescription"),
        status: loadError
          ? undefined
          : {
              label: settings.delivery_enabled
                ? tString("focused.status.on")
                : tString("focused.status.off"),
              tone: settings.delivery_enabled ? "positive" : "attention",
            },
      }}
    >
      {body}
    </DashboardTabShell>
  );
}
