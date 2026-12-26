import * as React from "react";
import { notifyManager, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  getMarketingSettings,
  updateMarketingSettings,
  type MarketingCreativeProfile,
  type MarketingSettings,
} from "@/api/marketing";

export const marketingSettingsQueryKey = (businessId: string) =>
  ["business", businessId, "marketing", "settings"] as const;

const emptyCreativeProfile = (): MarketingCreativeProfile => ({
  audience: "",
  voice: "",
  visual_mood: "",
  cta_style: "",
  hashtag_behavior: "",
  avoid_phrases: [],
  default_language: "",
  default_tone: "",
});

const defaultMarketingSettings = (): MarketingSettings => ({
  enabled: true,
  disabled_plays: [],
  creative_profile: emptyCreativeProfile(),
});

export function normalizeMarketingSettings(
  settings?: MarketingSettings,
): MarketingSettings {
  const profile = settings?.creative_profile;
  return {
    enabled: settings?.enabled ?? true,
    disabled_plays: [...(settings?.disabled_plays ?? [])],
    creative_profile: {
      audience: profile?.audience ?? "",
      voice: profile?.voice ?? "",
      visual_mood: profile?.visual_mood ?? "",
      cta_style: profile?.cta_style ?? "",
      hashtag_behavior: profile?.hashtag_behavior ?? "",
      avoid_phrases: [...(profile?.avoid_phrases ?? [])],
      default_language: profile?.default_language ?? "",
      default_tone: profile?.default_tone ?? "",
    },
  };
}

/** The settings that were changed, by name. */
type SettingsPatch = Partial<Omit<MarketingSettings, "creative_profile">> &
  Partial<MarketingCreativeProfile>;

function changedSettings(
  from: MarketingSettings,
  to: MarketingSettings,
): SettingsPatch {
  const flat = ({ creative_profile, ...rest }: MarketingSettings) => ({
    ...rest,
    ...creative_profile,
  });
  const before: Record<string, unknown> = flat(normalizeMarketingSettings(from));
  return Object.fromEntries(
    Object.entries(flat(normalizeMarketingSettings(to))).filter(
      ([name, value]) =>
        JSON.stringify(value) !== JSON.stringify(before[name]),
    ),
  );
}

function withPatch(
  settings: MarketingSettings,
  { enabled, disabled_plays, ...profile }: SettingsPatch,
): MarketingSettings {
  const base = normalizeMarketingSettings(settings);
  return {
    enabled: enabled ?? base.enabled,
    disabled_plays: disabled_plays ?? base.disabled_plays,
    creative_profile: { ...base.creative_profile!, ...profile },
  };
}

const isEmpty = (patch: SettingsPatch) => Object.keys(patch).length === 0;

const without = (patch: SettingsPatch, names: string[]): SettingsPatch =>
  Object.fromEntries(
    Object.entries(patch).filter(([name]) => !names.includes(name)),
  );

/** Saves of one venue, which go to the server one after another. */
interface SaveQueue {
  id: string;
  running: boolean;
  /** What the server holds; read from the cache when a run starts. */
  stored: MarketingSettings | null;
  sending: SettingsPatch;
  waiting: SettingsPatch;
  /** Changes that were taken back, for "retry". */
  failed: SettingsPatch;
}

const newQueue = (id: string): SaveQueue => ({
  id,
  running: false,
  stored: null,
  sending: {},
  waiting: {},
  failed: {},
});

/**
 * How saving goes. A store, like the query cache, so that both reach the page
 * in the same render: captions are written for the settings as soon as nothing
 * is being saved.
 */
function newSaveStatus() {
  let status = {
    saving: false,
    saved: false,
    saveError: null as string | null,
    rollbackOccurred: false,
  };
  const listeners = new Set<() => void>();
  return {
    get: () => status,
    set: (change: Partial<typeof status>) => {
      status = { ...status, ...change };
      listeners.forEach((listener) => listener());
    },
    subscribe: (listener: () => void) => {
      listeners.add(listener);
      return () => {
        listeners.delete(listener);
      };
    },
  };
}

function errorMessage(error: unknown): string | null {
  if (error instanceof Error) return error.message;
  return error ? String(error) : null;
}

export function useMarketingSettings(
  businessId: number | string | undefined,
  enabled = true,
) {
  const id = businessId == null ? "" : String(businessId);
  const qc = useQueryClient();
  const key = marketingSettingsQueryKey(id);
  const [status] = React.useState(newSaveStatus);
  const { saving, saved, saveError, rollbackOccurred } =
    React.useSyncExternalStore(status.subscribe, status.get, status.get);
  const query = useQuery({
    queryKey: key,
    queryFn: () => getMarketingSettings(id),
    enabled: !!id && enabled,
    staleTime: 60_000,
  });
  const queueRef = React.useRef(newQueue(id));
  if (queueRef.current.id !== id) queueRef.current = newQueue(id);

  // A field can be changed while another one is being saved: the change waits
  // its turn, so no control has to be disabled in the meantime.
  const enqueue = React.useCallback(
    async (patch: SettingsPatch) => {
      const queue = queueRef.current;
      const queryKey = marketingSettingsQueryKey(queue.id);
      const stored =
        queue.stored ?? qc.getQueryData<MarketingSettings>(queryKey);
      if (!stored) return;
      queue.stored = stored;
      queue.waiting = { ...queue.waiting, ...patch };
      const show = (change: Parameters<typeof status.set>[0]) =>
        notifyManager.batch(() => {
          if (queue.stored) {
            qc.setQueryData(
              queryKey,
              withPatch(withPatch(queue.stored, queue.sending), queue.waiting),
            );
          }
          notifyManager.schedule(() => status.set(change));
        });
      const running = queue.running;
      queue.running = true;
      await qc.cancelQueries({ queryKey });
      if (running) {
        if (queue.running) show({ saved: false });
        return;
      }
      show({ saved: false, saving: true });
      while (!isEmpty(queue.waiting)) {
        queue.sending = queue.waiting;
        queue.waiting = {};
        let failure: Error | null = null;
        try {
          queue.stored = normalizeMarketingSettings(
            await updateMarketingSettings(
              queue.id,
              withPatch(queue.stored, queue.sending),
            ),
          );
          // Re-enabling/disabling or toggling a play changes the live feed.
          void qc.invalidateQueries({
            queryKey: ["business", queue.id, "marketing", "suggestions"],
          });
        } catch (error) {
          failure = error instanceof Error ? error : new Error(String(error));
          // A field that was changed again meanwhile is sent next anyway.
          queue.failed = {
            ...queue.failed,
            ...without(queue.sending, Object.keys(queue.waiting)),
          };
        }
        queue.sending = {};
        show({
          ...(!failure && { saved: true }),
          ...(failure &&
            !isEmpty(queue.failed) && {
              saveError: failure.message,
              rollbackOccurred: true,
            }),
          ...(isEmpty(queue.waiting) && { saving: false }),
        });
      }
      queue.running = false;
      queue.stored = null;
    },
    [qc, status],
  );

  /** Only a change that was taken back and not made again is still an error. */
  const forgetFailed = React.useCallback((names: string[]) => {
    const queue = queueRef.current;
    queue.failed = without(queue.failed, names);
    if (isEmpty(queue.failed)) {
      status.set({ saveError: null, rollbackOccurred: false });
    }
  }, [status]);

  const save = React.useCallback(
    (next: MarketingSettings) => {
      const { stored, sending, waiting } = queueRef.current;
      const current = stored
        ? withPatch(withPatch(stored, sending), waiting)
        : (qc.getQueryData<MarketingSettings>(marketingSettingsQueryKey(id)) ??
          query.data);
      if (!id || !current) return;
      const patch = changedSettings(current, next);
      if (isEmpty(patch)) return;
      forgetFailed(Object.keys(patch));
      void enqueue(patch);
    },
    [enqueue, forgetFailed, id, qc, query.data],
  );

  // React Query hands back a fresh `query` object every render, so binding the
  // retry to it churned its identity on every render and made it unusable as
  // an effect dependency. Keep the callback stable and read the latest
  // refetch through a ref.
  const refetchRef = React.useRef(query.refetch);
  refetchRef.current = query.refetch;
  const retryLoad = React.useCallback(() => {
    void refetchRef.current();
  }, []);

  const retrySave = React.useCallback(() => {
    const { failed } = queueRef.current;
    if (isEmpty(failed)) return;
    forgetFailed(Object.keys(failed));
    void enqueue(failed);
  }, [enqueue, forgetFailed]);

  const hasSnapshot = query.data !== undefined;
  const [stickyLoadError, setStickyLoadError] = React.useState<string | null>(
    null,
  );
  React.useEffect(() => {
    if (query.error) {
      setStickyLoadError(errorMessage(query.error));
      return;
    }
    if (hasSnapshot) {
      setStickyLoadError(null);
    }
  }, [query.error, hasSnapshot]);
  const loadError = hasSnapshot ? null : stickyLoadError;
  const retryingLoad = Boolean(loadError) && !hasSnapshot && query.isFetching;

  // Same object until the stored settings change, so a re-render of the page
  // does not look like new settings to the drawer.
  const settings = React.useMemo(
    () => normalizeMarketingSettings(query.data ?? defaultMarketingSettings()),
    [query.data],
  );

  return {
    settings,
    hasSnapshot,
    loading:
      (query.isLoading || (!hasSnapshot && query.isFetching)) && !loadError,
    retryingLoad,
    saving,
    loadError,
    saveError,
    rollbackOccurred,
    saved,
    save,
    retryLoad,
    retrySave,
  };
}
