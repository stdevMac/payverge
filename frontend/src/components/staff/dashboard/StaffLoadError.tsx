"use client";

import React from "react";
import { Button } from "@nextui-org/react";
import {
  getTranslation,
  useSimpleLocale,
} from "@/i18n/SimpleTranslationProvider";

/** Shown in place of a staff portal list that failed to load. */
export default function StaffLoadError({
  onRetry,
  retrying = false,
}: {
  onRetry: () => void;
  retrying?: boolean;
}) {
  const { locale } = useSimpleLocale();
  const t = (key: string) =>
    String(getTranslation(`staffHome.loadError.${key}`, locale));
  return (
    <div
      role="alert"
      className="flex flex-col items-start gap-3 rounded-xl border border-warm-200 p-4"
    >
      <p className="text-sm text-ink-600">{t("message")}</p>
      <Button
        size="sm"
        variant="bordered"
        onPress={onRetry}
        isLoading={retrying}
      >
        {t("retry")}
      </Button>
    </div>
  );
}
