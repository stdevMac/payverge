"use client";

import React, { useCallback, useMemo } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useSimpleLocale, getTranslation } from "@/i18n/SimpleTranslationProvider";
import { logbookApi, type ShiftNoteCategory } from "@/api/logbook";
import { queryKeys } from "@/api/queryKeys";
import { scheduleSettingsApi } from "@/api/scheduleSettings";
import { TIME_SHORT } from "@/utils/businessTime";
import { intlLocaleFor } from "@/utils/intlLocale";
import { formatShiftNoteDay } from "@/utils/shiftNotes";
import { useToast } from "@/contexts/ToastContext";
import StaffLoadError from "./StaffLoadError";
import LogbookView, { type LogbookLabels } from "./LogbookView";

// Data container for the staff "More → Logbook" surface. Mounts only when the
// staff member opens Logbook (StaffMore render-prop), so the feed fetch stays
// dormant until then. Owns the recent-notes query + the create mutation
// (invalidate-on-success), and builds the localized `labels` object from the
// staffLogbook namespace before handing it to the presentational LogbookView.
// NO money on this wire.

const CATS: ShiftNoteCategory[] = ["sales", "guests", "staffing", "maintenance", "other"];

export default function LogbookContainer({ businessId }: { businessId: string }) {
  const { locale } = useSimpleLocale();
  const qc = useQueryClient();
  const toast = useToast();

  const t = useCallback(
    (key: string): string => {
      const v = getTranslation(`staffLogbook.${key}`, locale);
      return typeof v === "string" ? v : key;
    },
    [locale],
  );

  const labels: LogbookLabels = useMemo(
    () => ({
      title: t("title"),
      subtitle: t("subtitle"),
      composeLabel: t("composeLabel"),
      categoryLabel: t("categoryLabel"),
      contentLabel: t("contentLabel"),
      contentPlaceholder: t("contentPlaceholder"),
      submit: t("submit"),
      emptyTitle: t("emptyTitle"),
      emptySubtitle: t("emptySubtitle"),
      loading: t("loading"),
      categories: CATS.reduce(
        (acc, c) => ({ ...acc, [c]: t(`categories.${c}`) }),
        {} as Record<ShiftNoteCategory, string>,
      ),
    }),
    [t],
  );

  const listQuery = useQuery({
    queryKey: queryKeys.logbook.recent(businessId),
    queryFn: () => logbookApi.listRecent(businessId),
  });
  const settingsQuery = useQuery({
    queryKey: ["schedule", businessId, "settings"],
    queryFn: () => scheduleSettingsApi.get(businessId),
    staleTime: 5 * 60 * 1000,
    retry: false,
  });
  const timeZone = settingsQuery.data?.timezone;
  const formatTime = useCallback(
    (iso: string) =>
      new Intl.DateTimeFormat(intlLocaleFor(locale), {
        ...TIME_SHORT,
        timeZone,
      }).format(new Date(iso)),
    [locale, timeZone],
  );

  const create = useMutation({
    mutationFn: (input: { category: ShiftNoteCategory; content: string }) =>
      logbookApi.create(businessId, input),
    onSuccess: () => {
      toast.showSuccess(t("saved"));
      void qc.invalidateQueries({ queryKey: queryKeys.logbook.recent(businessId) });
    },
    onError: () => toast.showError(t("saveError")),
  });

  return (
    <LogbookView
      notes={listQuery.data ?? []}
      labels={labels}
      formatDay={(day) => formatShiftNoteDay(day, locale)}
      formatTime={formatTime}
      loading={listQuery.isLoading}
      loadError={
        listQuery.isError && !listQuery.data ? (
          <StaffLoadError
            onRetry={() => void listQuery.refetch()}
            retrying={listQuery.isFetching}
          />
        ) : null
      }
      submitting={create.isPending}
      onSubmit={(input) => create.mutateAsync(input)}
    />
  );
}
