"use client";

import React from "react";
import { Button } from "@nextui-org/react";

interface CRMLoadErrorProps {
  message: string;
  retryLabel: string;
  retrying?: boolean;
  onRetry: () => void;
}

/** Shown in place of CRM content that could not be loaded. */
export default function CRMLoadError({
  message,
  retryLabel,
  retrying = false,
  onRetry,
}: CRMLoadErrorProps) {
  return (
    <div className="rounded-xl border border-amber-200 bg-amber-50 px-4 py-6 text-center">
      <p className="text-sm text-amber-800" role="alert">
        {message}
      </p>
      <Button
        variant="bordered"
        size="sm"
        radius="lg"
        onPress={onRetry}
        isLoading={retrying}
        className="mt-3 border-amber-300 bg-white font-medium text-amber-900 hover:bg-amber-100"
      >
        {retryLabel}
      </Button>
    </div>
  );
}
