"use client";

import React, {
  createContext,
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
} from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  claimOperationalAlert,
  fetchOperationalAlertSettings,
  fetchOperationalAlerts,
  OperationalAlertConflictError,
  resolveOperationalAlert,
  type OperationalAlert,
  type OperationalAlertPreferenceType,
  type OperationalAlertResourceType,
  type OperationalAlertSettings,
  type OperationalAlertStatus,
  type OperationalAlertType,
} from "@/api/operationalAlerts";
import { queryKeys } from "@/api/queryKeys";
import { usePathname, useRouter } from "next/navigation";
import { useToast } from "@/contexts/ToastContext";
import { useStaffPermissionsContext } from "@/contexts/StaffPermissionsContext";
import { hasPerm } from "@/constants/permissions";
import { isOwnAction, takeOwnAction } from "@/lib/ownActions";
import {
  clearAll as clearUnsavedChanges,
  hasUnsavedChanges,
} from "@/hooks/unsavedChangesRegistry";
import ConfirmationModal from "@/components/business/modals/ConfirmationModal";
import { showOrderAlertToast } from "./showOrderAlertToast";
import { useSSEEvents, type SSEEvent } from "@/hooks/useSSEEvents";
import { useSoundLeadership } from "@/hooks/useSoundLeadership";
import {
  createOperationalAlertSoundEngine,
  getLocalAlertSoundOverrides,
  saveLocalAlertSoundOverrides,
} from "@/utils/operationalAlertSound";
import { getChatSoundPrefs } from "@/utils/chatSoundPrefs";
import {
  getTranslation,
  useSimpleLocale,
} from "@/i18n/SimpleTranslationProvider";
import {
  localizeAlert,
  localizeClaimConflict,
  orderAlertActions,
} from "./operationalAlertCopy";
import { isStaleServiceCall } from "./serviceCallTtl";
import type { Locale } from "@/i18n/localeRegistry";

const ACTIVE_ALERT_FILTERS = {
  status: ["open", "claimed"] as OperationalAlertStatus[],
};

const EMPTY_COUNTS = {
  bills: 0,
  kitchen: 0,
  reservations: 0,
  delivery: 0,
  tables: 0,
} as const;

const ALERT_COUNT_BUCKETS: Partial<
  Record<OperationalAlertType, keyof OperationalAlertCounts>
> = {
  order_new: "bills",
  bill_new: "bills",
  kitchen_order_ready: "kitchen",
  reservation_new: "reservations",
  reservation_approval: "reservations",
  delivery_new: "delivery",
  service_call: "tables",
};

type OperationalAlertCounts = Record<
  "bills" | "kitchen" | "reservations" | "delivery" | "tables",
  number
>;

export interface OperationalAlertsContextValue {
  alerts: OperationalAlert[];
  settings: OperationalAlertSettings | null;
  counts: OperationalAlertCounts;
  audioBlocked: boolean;
  /** The venue keeps sound off, but this device has it on. */
  deviceSoundOn: boolean;
  /** Also turns sound on for this device when the venue keeps it off. */
  enableSound: () => Promise<void>;
  /** Takes back this device's own choice; the venue setting stays. */
  disableDeviceSound: () => void;
  claimAlert: (
    alertId: number,
    source: string,
    staffId?: number,
  ) => Promise<void>;
  resolveAlert: (alertId: number, reason: string) => Promise<void>;
  claimByResource: (
    resourceType: OperationalAlertResourceType,
    resourceId: number,
    source: string,
  ) => Promise<void>;
  getAlertForResource: (
    resourceType: OperationalAlertResourceType,
    resourceId: number,
  ) => OperationalAlert | null;
}

export const OperationalAlertsContext = createContext<
  OperationalAlertsContextValue | undefined
>(undefined);

interface OperationalAlertsProviderProps {
  businessId: number;
  enabled: boolean;
  children: React.ReactNode;
}

const isActiveStatus = (status: unknown): status is "open" | "claimed" =>
  status === "open" || status === "claimed";

const isTerminalStatus = (
  status: unknown,
): status is "resolved" | "dismissed" =>
  status === "resolved" || status === "dismissed";

const isSnoozed = (alert: OperationalAlert): boolean => {
  if (!alert.snoozed_until) return false;
  const until = Date.parse(alert.snoozed_until);
  return Number.isFinite(until) && until > Date.now();
};

/** A table asked for the bill and still waits for somebody. */
const isOpenBillCall = (alert: OperationalAlert): boolean =>
  alert.alert_type === "service_call" &&
  isActiveStatus(alert.status) &&
  alert.metadata?.reason === "check";

/** Events after which such a table may owe a different amount. Accepting a later
 *  order adds to the bill and sends only `order.updated`. */
const AMOUNT_EVENTS = new Set([
  "bill.updated",
  "order.updated",
  "payment.received",
]);

const extractAlertFromEvent = (
  data: Record<string, unknown>,
): OperationalAlert | null => {
  if (typeof data.id === "number" && Number.isFinite(data.id)) {
    return data as unknown as OperationalAlert;
  }

  const nestedAlert = data.alert;
  if (
    nestedAlert &&
    typeof nestedAlert === "object" &&
    !Array.isArray(nestedAlert) &&
    typeof (nestedAlert as { id?: unknown }).id === "number"
  ) {
    return nestedAlert as OperationalAlert;
  }

  return null;
};

const alertTypeRepeats = (
  settings: OperationalAlertSettings,
  alertType: OperationalAlertType,
): boolean => {
  const alertTypeSetting =
    settings.event_settings?.[alertType as OperationalAlertPreferenceType];

  if (!alertTypeSetting?.enabled) return false;
  if (typeof alertTypeSetting.repeating === "boolean") {
    return alertTypeSetting.repeating;
  }
  return Number(alertTypeSetting.repeat_interval_seconds ?? 0) > 0;
};

/**
 * Whether visuals (toast) may show for this alert type. Decision (2026-07-05):
 * toasts respect the per-type `enabled` setting, matching sounds and browser
 * notifications — an operator who disabled a type in notification preferences
 * expects NO pings of any kind for it. `null` settings (still loading) fail
 * open so the first alert of a session is never dropped. The alerts list /
 * badges / counts still update regardless — `enabled` gates interruptions,
 * not data.
 */
const alertTypeAllowsToast = (
  settings: OperationalAlertSettings | null,
  alertType: OperationalAlertType,
): boolean => {
  if (!settings) return true;
  if (!settings.enabled) return false;
  return (
    settings.event_settings?.[alertType as OperationalAlertPreferenceType]
      ?.enabled !== false
  );
};

/** Without a setting of its own a type interrupts only when it matters. */
const isUrgentAlert = (alert: OperationalAlert): boolean =>
  alert.priority === "urgent" || alert.priority === "high";

const alertAllowsSound = (
  settings: OperationalAlertSettings,
  alert: OperationalAlert,
): boolean => {
  const alertTypeSetting =
    settings.event_settings?.[
      alert.alert_type as OperationalAlertPreferenceType
    ];
  if (!alertTypeSetting) return isUrgentAlert(alert);
  if (!alertTypeSetting.enabled) return false;
  if (
    alertTypeSetting.sound_enabled === false ||
    alertTypeSetting.sound === false
  ) {
    return false;
  }
  return true;
};

const alertAllowsBrowserNotification = (
  settings: OperationalAlertSettings,
  alert: OperationalAlert,
): boolean => {
  const alertTypeSetting =
    settings.event_settings?.[
      alert.alert_type as OperationalAlertPreferenceType
    ];
  if (!alertTypeSetting) return isUrgentAlert(alert);
  if (!alertTypeSetting.enabled) return false;
  if (
    alertTypeSetting.browser_notifications_enabled === false ||
    alertTypeSetting.browser_notification === false
  ) {
    return false;
  }
  return true;
};

/** Announces something this person did here a moment ago. */
const isOwnAlert = (alert: OperationalAlert): boolean => {
  switch (alert.alert_type) {
    case "payment_received":
      return isOwnAction("payment", alert.metadata?.client_key);
    case "order_new":
      // One note, one order: the next one on this bill is someone else's.
      return (
        isOwnAction("bill", alert.metadata?.client_key) ||
        takeOwnAction("bill", alert.metadata?.bill_id)
      );
    case "bill_new":
      return (
        isOwnAction("bill", alert.metadata?.client_key) ||
        isOwnAction("bill", alert.resource_id)
      );
    case "kitchen_order_ready":
      return isOwnAction("approval", alert.resource_id);
    default:
      return false;
  }
};

const showAlertBrowserNotification = (
  alert: OperationalAlert,
  settings: OperationalAlertSettings | null,
  locale: Locale,
): void => {
  if (
    !settings?.enabled ||
    !settings.browser_notifications_enabled ||
    !alertAllowsBrowserNotification(settings, alert) ||
    typeof window === "undefined" ||
    !("Notification" in window) ||
    Notification.permission !== "granted"
  ) {
    return;
  }

  const localized = localizeAlert(alert, locale);
  new Notification(localized.title, {
    body: localized.body || undefined,
    icon: "/favicon.ico",
    badge: "/favicon.ico",
  });
};

const requestBrowserNotificationPermission = async (): Promise<void> => {
  if (
    typeof window === "undefined" ||
    !("Notification" in window) ||
    Notification.permission !== "default"
  ) {
    return;
  }
  await Notification.requestPermission();
};

const uniqueRepeatingAlertTypes = (
  alerts: OperationalAlert[],
  settings: OperationalAlertSettings | null,
  soundOn: boolean,
): OperationalAlertType[] => {
  if (!settings?.enabled || !soundOn) return [];

  const alertTypes = new Set<OperationalAlertType>();
  for (const alert of alerts) {
    if (
      alert.status === "open" &&
      !isSnoozed(alert) &&
      alertTypeRepeats(settings, alert.alert_type)
    ) {
      alertTypes.add(alert.alert_type);
    }
  }

  return Array.from(alertTypes);
};

export function OperationalAlertsProvider({
  businessId,
  enabled,
  children,
}: OperationalAlertsProviderProps) {
  const queryClient = useQueryClient();
  const toast = useToast();
  const { locale } = useSimpleLocale();
  const router = useRouter();
  const pathname = usePathname();
  const { isStaff, permissions } = useStaffPermissionsContext();
  // They get the payment itself on screen (payment.received), so its alert
  // must not say the same thing a second time.
  const seesPaymentMoments = !isStaff || hasPerm(permissions, "financial:read");
  // Who only cooks has nothing to do about bills and payments.
  const onlyCooks =
    isStaff &&
    hasPerm(permissions, "orders:kitchen") &&
    !hasPerm(permissions, "bills:write");
  // Orders are approved or cancelled at the top of Kitchen; staff without
  // Kitchen do it in Bills. Read through a ref: the toast outlives the render
  // that made it. `kitchenStatus` leaves the kitchen display, which shows only
  // approved orders.
  const openOrders = useCallback(() => {
    const tab =
      !isStaff ||
      hasPerm(permissions, "orders:read") ||
      hasPerm(permissions, "orders:kitchen")
        ? "kitchen&kitchenStatus=pending"
        : "bills";
    router.push(`${pathname}?tab=${tab}`);
  }, [isStaff, pathname, permissions, router]);
  const [askingToLeave, setAskingToLeave] = useState(false);
  const reviewOrders = useCallback(() => {
    // Leaving would drop an edit that started after the toast appeared.
    if (hasUnsavedChanges()) setAskingToLeave(true);
    else openOrders();
  }, [openOrders]);
  const reviewOrdersRef = useRef(reviewOrders);
  useEffect(() => {
    reviewOrdersRef.current = reviewOrders;
  }, [reviewOrders]);
  const [alerts, setAlerts] = useState<OperationalAlert[]>([]);
  const alertsRef = useRef(alerts);
  useEffect(() => {
    alertsRef.current = alerts;
  }, [alerts]);
  const [soundEngine] = useState(() => createOperationalAlertSoundEngine());
  const [audioBlocked, setAudioBlocked] = useState(
    () => soundEngine.getState().blocked,
  );
  const shouldFetch = enabled && businessId > 0;
  // Bumped when THIS tab acquires sound leadership (e.g. the previous leader
  // tab closed mid-alarm). The repeating-sound effect below depends on it so
  // the surviving tab re-evaluates open repeating alerts and takes over the
  // alarm instead of staying silent.
  const [leaderEpoch, setLeaderEpoch] = useState(0);
  const handleLeadershipAcquired = useCallback(
    () => setLeaderEpoch((epoch) => epoch + 1),
    [],
  );
  const isSoundLeader = useSoundLeadership(
    businessId,
    handleLeadershipAcquired,
  );

  const activeAlertsQueryKey = useMemo(
    () => queryKeys.alerts.active(String(businessId), ACTIVE_ALERT_FILTERS),
    [businessId],
  );
  const settingsQueryKey = useMemo(
    () => queryKeys.alerts.settings(String(businessId)),
    [businessId],
  );
  const recentAlertsQueryKey = useMemo(
    () => queryKeys.alerts.recent(String(businessId)),
    [businessId],
  );

  const activeAlertsQuery = useQuery({
    queryKey: activeAlertsQueryKey,
    queryFn: () => fetchOperationalAlerts(businessId, ACTIVE_ALERT_FILTERS),
    enabled: shouldFetch,
  });

  const settingsQuery = useQuery({
    queryKey: settingsQueryKey,
    queryFn: () => fetchOperationalAlertSettings(businessId),
    enabled: shouldFetch,
  });

  useEffect(() => {
    if (!shouldFetch) {
      setAlerts([]);
      return;
    }

    if (activeAlertsQuery.data?.alerts) {
      setAlerts(
        activeAlertsQuery.data.alerts.filter(
          (alert) => !isStaleServiceCall(alert),
        ),
      );
    }
  }, [activeAlertsQuery.data?.alerts, shouldFetch]);

  const settings = shouldFetch ? (settingsQuery.data ?? null) : null;
  // The venue decides for every device; a device may turn sound on for itself,
  // so a kitchen tablet can ring while the dining room stays quiet.
  const [deviceSound, setDeviceSound] = useState(
    () => getLocalAlertSoundOverrides().enabled === true,
  );
  const soundOn = settings?.sound_enabled === true || deviceSound;

  const patchAlert = useCallback(
    (alert: OperationalAlert, eventType?: string) => {
      queryClient.setQueryData<{ alerts: OperationalAlert[] }>(
        recentAlertsQueryKey,
        (current) => {
          if (!current) return current;
          const existingIndex = current.alerts.findIndex(
            (currentAlert) => currentAlert.id === alert.id,
          );
          if (existingIndex === -1) {
            return { alerts: [alert, ...current.alerts].slice(0, 50) };
          }
          const nextAlerts = [...current.alerts];
          nextAlerts[existingIndex] = {
            ...nextAlerts[existingIndex],
            ...alert,
          };
          return { ...current, alerts: nextAlerts };
        },
      );
      setAlerts((currentAlerts) => {
        const shouldRemove =
          eventType === "alert.resolved" ||
          eventType === "alert.dismissed" ||
          isTerminalStatus(alert.status);

        if (shouldRemove) {
          return currentAlerts.filter(
            (currentAlert) => currentAlert.id !== alert.id,
          );
        }
        if (!isActiveStatus(alert.status) || isStaleServiceCall(alert)) {
          return currentAlerts.filter(
            (currentAlert) => currentAlert.id !== alert.id,
          );
        }

        const existingIndex = currentAlerts.findIndex(
          (currentAlert) => currentAlert.id === alert.id,
        );
        if (existingIndex === -1) {
          return [...currentAlerts, alert];
        }

        const nextAlerts = [...currentAlerts];
        nextAlerts[existingIndex] = {
          ...nextAlerts[existingIndex],
          ...alert,
        };
        return nextAlerts;
      });
    },
    [queryClient, recentAlertsQueryKey],
  );

  const handleAlertEvent = useCallback(
    (event: SSEEvent) => {
      if (event.type === "chat.announcement" || event.type === "chat.message") {
        // Manager announcements get a discreet default-on sound; regular chat
        // traffic is badge-only unless the operator opts in on this device.
        // Neither is an alert.* frame, so this must never fall through to
        // patchAlert below.
        const prefs = getChatSoundPrefs();
        const wantsSound =
          event.type === "chat.announcement"
            ? prefs.announcementSound
            : prefs.messageSound;
        if (
          wantsSound &&
          isSoundLeader.current &&
          settings?.enabled &&
          soundOn &&
          !getLocalAlertSoundOverrides().muted
        ) {
          void soundEngine
            .playOnce({ alertTypes: [], volume: settings.volume })
            .then(() => {
              setAudioBlocked(soundEngine.getState().blocked);
            });
        }
        return;
      }

      if (
        AMOUNT_EVENTS.has(event.type) &&
        alertsRef.current.some(isOpenBillCall)
      ) {
        void queryClient.invalidateQueries({ queryKey: activeAlertsQueryKey });
        return;
      }

      if (!event.type.startsWith("alert.")) return;

      const alert = extractAlertFromEvent(event.data);
      if (!alert) return;

      if (event.type === "alert.created") {
        const isUrgent = isUrgentAlert(alert);
        // Localize at render time: backend stores English title/body but carries
        // structured metadata + alert_type; present the operator's locale. (R3-AI-8)
        // Toasts respect the per-type `enabled` preference (see
        // alertTypeAllowsToast) — disabled types stay in the list/badges only.
        const isOwn = isOwnAlert(alert);
        if (
          !isOwn &&
          !(alert.alert_type === "payment_received" && seesPaymentMoments) &&
          !(
            onlyCooks &&
            (alert.alert_type === "payment_received" ||
              alert.alert_type === "bill_new")
          ) &&
          alertTypeAllowsToast(settings, alert.alert_type)
        ) {
          const localized = localizeAlert(alert, locale);
          if (alert.alert_type === "order_new" && !hasUnsavedChanges()) {
            const actions = orderAlertActions(locale);
            showOrderAlertToast({
              alertId: alert.id,
              title: localized.title,
              body: localized.body || undefined,
              reviewLabel: actions.review,
              dismissLabel: actions.dismiss,
              onReview: () => reviewOrdersRef.current(),
            });
          } else if (isUrgent && alert.alert_type !== "kitchen_order_ready") {
            // An approved order is good news, not a warning.
            toast.showWarning?.(localized.title, localized.body || undefined);
          } else {
            toast.showInfo?.(localized.title, localized.body || undefined);
          }
        }
        // Visuals (toast, badges, counts) render in every tab; only the
        // sound-leader tab plays audio / posts browser notifications so
        // operators with multiple tabs open don't get a chorus of alerts.
        if (!isOwn && isSoundLeader.current) {
          showAlertBrowserNotification(alert, settings, locale);
        }
        const overrides = getLocalAlertSoundOverrides();
        if (
          isSoundLeader.current &&
          settings?.enabled &&
          soundOn &&
          !overrides.muted &&
          alertAllowsSound(settings, alert) &&
          !alertTypeRepeats(settings, alert.alert_type)
        ) {
          void soundEngine
            .playOnce({
              alertTypes: [alert.alert_type],
              volume: settings.volume,
              emphasize: isUrgent,
            })
            .then(() => {
              setAudioBlocked(soundEngine.getState().blocked);
            });
        }
      }

      patchAlert(alert, event.type);
      // Live events go to everybody, so the amount to collect is not in them.
      if (isOpenBillCall(alert)) {
        void queryClient.invalidateQueries({ queryKey: activeAlertsQueryKey });
      }

      // Keep the "what did I miss" popover honest: any alert.* frame
      // (created/updated/claimed/resolved/…) makes its cached 7-day feed
      // stale. Invalidation refetches only if the popover is open (the panel
      // unmounts when closed) and otherwise just marks it stale for next open.
      void queryClient.invalidateQueries({ queryKey: recentAlertsQueryKey });
    },
    [
      activeAlertsQueryKey,
      isSoundLeader,
      locale,
      onlyCooks,
      patchAlert,
      queryClient,
      recentAlertsQueryKey,
      seesPaymentMoments,
      settings,
      soundEngine,
      soundOn,
      toast,
    ],
  );

  const handleReconnect = useCallback(() => {
    void queryClient.invalidateQueries({ queryKey: activeAlertsQueryKey });
    void queryClient.invalidateQueries({ queryKey: settingsQueryKey });
  }, [activeAlertsQueryKey, queryClient, settingsQueryKey]);

  useSSEEvents({
    businessId,
    enabled: shouldFetch,
    onEvent: handleAlertEvent,
    onReconnect: handleReconnect,
  });

  const repeatingAlertTypes = useMemo(
    () => uniqueRepeatingAlertTypes(alerts, settings, soundOn),
    [alerts, settings, soundOn],
  );

  useEffect(() => {
    const overrides = getLocalAlertSoundOverrides();
    // Leadership lives in a ref (no re-render on change); `leaderEpoch` bumps
    // when THIS tab acquires the Web Lock, so a surviving tab that inherits
    // leadership mid-alarm re-runs this effect immediately and takes over the
    // repeating sound instead of staying silent until the next SSE event.
    const shouldRepeat =
      isSoundLeader.current &&
      settings?.enabled === true &&
      soundOn &&
      !overrides.muted &&
      repeatingAlertTypes.length > 0;

    if (!shouldRepeat || !settings) {
      soundEngine.stopRepeating();
      setAudioBlocked(soundEngine.getState().blocked);
      return;
    }

    void Promise.resolve(
      soundEngine.startRepeating({
        alertTypes: repeatingAlertTypes,
        volume: settings.volume,
        repeatIntervalSeconds: settings.repeat_interval_seconds,
      }),
    ).then(() => {
      setAudioBlocked(soundEngine.getState().blocked);
    });

    return () => {
      soundEngine.stopRepeating();
    };
  }, [
    isSoundLeader,
    leaderEpoch,
    repeatingAlertTypes,
    settings,
    soundEngine,
    soundOn,
  ]);

  const enableSound = useCallback(async () => {
    await soundEngine.unlock();
    if (settings?.sound_enabled === false) {
      saveLocalAlertSoundOverrides({ enabled: true });
      setDeviceSound(true);
      // Proof that this device can be heard.
      await soundEngine.playOnce({ alertTypes: [], volume: settings.volume });
    }
    if (settings?.browser_notifications_enabled) {
      await requestBrowserNotificationPermission();
    }
    setAudioBlocked(soundEngine.getState().blocked);
  }, [settings, soundEngine]);

  const disableDeviceSound = useCallback(() => {
    saveLocalAlertSoundOverrides({ enabled: false });
    setDeviceSound(false);
  }, []);

  // Browsers block Web Audio until a user gesture. Unlock on the first
  // pointer/key interaction that is accepted so the operator never misses the first alert of a
  // session; the explicit EnableAlertSoundButton remains the manual fallback.
  useEffect(() => {
    if (!shouldFetch) return;

    // On a touch screen the press only counts when the finger lifts, so keep
    // listening until the sound has started.
    const gestures = ["pointerdown", "pointerup", "keydown"] as const;
    const stopListening = () => {
      for (const type of gestures) window.removeEventListener(type, unlock);
    };
    const unlock = () => {
      void soundEngine.unlock().then(() => {
        const { blocked } = soundEngine.getState();
        if (!blocked) stopListening();
        setAudioBlocked(blocked);
      });
    };
    for (const type of gestures) window.addEventListener(type, unlock);

    return stopListening;
  }, [shouldFetch, soundEngine]);

  const claimAlert = useCallback(
    async (alertId: number, source: string, staffId?: number) => {
      if (!shouldFetch) return;

      try {
        const claimedAlert =
          staffId && staffId > 0
            ? await claimOperationalAlert(businessId, alertId, source, staffId)
            : await claimOperationalAlert(businessId, alertId, source);
        patchAlert(claimedAlert);
      } catch (error) {
        if (error instanceof OperationalAlertConflictError) {
          // Someone else got there first (HTTP 409). Not an error from the
          // operator's point of view: tell them who has it and resync.
          toast.showInfo?.(localizeClaimConflict(locale, error.claimedByName));
          await queryClient.invalidateQueries({
            queryKey: activeAlertsQueryKey,
          });
          await queryClient.invalidateQueries({
            queryKey: recentAlertsQueryKey,
          });
          return;
        }
        throw error;
      }
      await queryClient.invalidateQueries({ queryKey: activeAlertsQueryKey });
      await queryClient.invalidateQueries({ queryKey: recentAlertsQueryKey });
    },
    [
      activeAlertsQueryKey,
      businessId,
      locale,
      patchAlert,
      queryClient,
      recentAlertsQueryKey,
      shouldFetch,
      toast,
    ],
  );

  const resolveAlert = useCallback(
    async (alertId: number, reason: string) => {
      if (!shouldFetch) return;

      try {
        const resolvedAlert = await resolveOperationalAlert(
          businessId,
          alertId,
          reason,
        );
        patchAlert(resolvedAlert, "alert.resolved");
      } catch (error) {
        if (error instanceof OperationalAlertConflictError) {
          toast.showInfo?.(localizeClaimConflict(locale, error.claimedByName));
          await queryClient.invalidateQueries({
            queryKey: activeAlertsQueryKey,
          });
          await queryClient.invalidateQueries({
            queryKey: recentAlertsQueryKey,
          });
          return;
        }
        throw error;
      }

      await queryClient.invalidateQueries({ queryKey: activeAlertsQueryKey });
      await queryClient.invalidateQueries({ queryKey: recentAlertsQueryKey });
    },
    [
      activeAlertsQueryKey,
      businessId,
      locale,
      patchAlert,
      queryClient,
      recentAlertsQueryKey,
      shouldFetch,
      toast,
    ],
  );

  const getAlertForResource = useCallback(
    (
      resourceType: OperationalAlertResourceType,
      resourceId: number,
    ): OperationalAlert | null =>
      alerts.find(
        (alert) =>
          alert.resource_type === resourceType &&
          alert.resource_id === resourceId,
      ) ?? null,
    [alerts],
  );

  const claimByResource = useCallback(
    async (
      resourceType: OperationalAlertResourceType,
      resourceId: number,
      source: string,
    ) => {
      const alert = getAlertForResource(resourceType, resourceId);
      if (!alert || alert.status !== "open") return;
      await claimAlert(alert.id, source);
    },
    [claimAlert, getAlertForResource],
  );

  const counts = useMemo<OperationalAlertCounts>(() => {
    const nextCounts: OperationalAlertCounts = { ...EMPTY_COUNTS };
    for (const alert of alerts) {
      if (!isActiveStatus(alert.status)) continue;
      const bucket = ALERT_COUNT_BUCKETS[alert.alert_type];
      if (bucket) nextCounts[bucket] += 1;
    }
    return nextCounts;
  }, [alerts]);

  const value = useMemo<OperationalAlertsContextValue>(
    () => ({
      alerts,
      settings,
      counts,
      audioBlocked,
      deviceSoundOn: settings?.sound_enabled === false && deviceSound,
      enableSound,
      disableDeviceSound,
      claimAlert,
      resolveAlert,
      claimByResource,
      getAlertForResource,
    }),
    [
      alerts,
      audioBlocked,
      claimAlert,
      resolveAlert,
      claimByResource,
      counts,
      deviceSound,
      disableDeviceSound,
      enableSound,
      getAlertForResource,
      settings,
    ],
  );

  const unsavedCopy = (key: string) =>
    String(getTranslation(`businessDashboard.unsavedChanges.${key}`, locale));

  return (
    <OperationalAlertsContext.Provider value={value}>
      {children}
      <ConfirmationModal
        isOpen={askingToLeave}
        onOpenChange={() => setAskingToLeave(false)}
        title={unsavedCopy("title")}
        description={unsavedCopy("description")}
        confirmLabel={unsavedCopy("discard")}
        cancelLabel={unsavedCopy("keepEditing")}
        isDanger
        onConfirm={() => {
          clearUnsavedChanges();
          openOrders();
        }}
      />
    </OperationalAlertsContext.Provider>
  );
}
