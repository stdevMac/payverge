"use client";

import { AlertCircle } from "lucide-react";
import { Button } from "@nextui-org/react";

/** Shown when a storefront section could not load; unlike "not available". */
export default function StorefrontLoadError({
  t,
  onRetry,
}: {
  t: (key: string) => string;
  onRetry?: () => void;
}) {
  return (
    <div
      role="alert"
      className="mx-auto max-w-2xl rounded-lg border border-amber-200 bg-amber-50 px-6 py-8 text-center"
    >
      <AlertCircle
        className="mx-auto mb-2 h-8 w-8 text-amber-600"
        aria-hidden="true"
      />
      <p className="mb-3 text-sm text-amber-900">
        {t("businessPage.error.unavailableBody")}
      </p>
      <Button size="sm" variant="bordered" onPress={() => onRetry?.()}>
        {t("businessPage.error.retry")}
      </Button>
    </div>
  );
}
