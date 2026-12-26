"use client";

import React, { useState } from "react";
import { Button } from "@nextui-org/react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import {
  getTranslation,
  useSimpleLocale,
} from "@/i18n/SimpleTranslationProvider";
import { getOwnPinStatus } from "@/api/staff";
import StaffPinModal from "../StaffPinModal";
import StaffLoadError from "./StaffLoadError";

/** Profile entry where staff set, or change, the PIN they use at the kiosk. */
export default function StaffPinSection({
  businessId,
  staffId,
  email,
}: {
  businessId: string;
  staffId: number;
  email?: string;
}) {
  const { locale } = useSimpleLocale();
  const queryClient = useQueryClient();
  const [open, setOpen] = useState(false);
  const queryKey = ["staff", businessId, "own-pin", staffId];
  const statusQuery = useQuery({ queryKey, queryFn: getOwnPinStatus });
  const t = (key: string) =>
    String(getTranslation(`managerPin.set.${key}`, locale));

  if (statusQuery.isError && statusQuery.data === undefined) {
    return (
      <StaffLoadError
        onRetry={() => void statusQuery.refetch()}
        retrying={statusQuery.isFetching}
      />
    );
  }
  const hasPin = statusQuery.data?.hasPin === true;

  return (
    <section
      aria-label={t("profileTitle")}
      className="flex items-center justify-between gap-3 rounded-xl border border-warm-200 p-4"
    >
      <div className="min-w-0">
        <h3 className="text-sm font-medium text-ink-900">
          {t("profileTitle")}
        </h3>
        {statusQuery.data?.missing ? (
          <p className="text-xs font-medium text-amber-800">{t("missing")}</p>
        ) : (
          <p className="text-xs text-ink-500">{t("profileHint")}</p>
        )}
      </div>
      <Button
        size="sm"
        variant="bordered"
        className="shrink-0"
        isLoading={statusQuery.isLoading}
        onPress={() => setOpen(true)}
      >
        {t(hasPin ? "profileChange" : "profileSet")}
      </Button>
      <StaffPinModal
        isOpen={open}
        onClose={() => setOpen(false)}
        businessId={businessId}
        staffId={staffId}
        email={email}
        requireCurrentPin={hasPin}
        onSaved={() => 
          queryClient.setQueryData(queryKey, { hasPin: true, missing: false })
        }
      />
    </section>
  );
}
