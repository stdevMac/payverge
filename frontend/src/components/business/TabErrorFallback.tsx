"use client";

import React from "react";
import type { FallbackProps } from "react-error-boundary";
import { retryAfterError } from "@/utils/chunkLoadError";

interface TabErrorFallbackProps extends FallbackProps {
  // tString comes from the dashboard page's operator i18n provider, which
  // survives a tab-only crash (the ErrorBoundary sits INSIDE the provider).
  tString: (key: string, params?: Record<string, string | number>) => string;
}

/**
 * In-page fallback for a single dashboard tab. A throw in one god-component
 * (Accounting / Reservations / Fiscal / Inventory) is contained here instead
 * of unwinding to the route boundary and blanking the entire console mid-service.
 *
 * ChunkLoadError is special: webpack caches the rejected chunk promise, so
 * resetErrorBoundary() re-throws the same error. Full page reload recovers.
 */
export default function TabErrorFallback({
  error,
  resetErrorBoundary,
  tString,
}: TabErrorFallbackProps) {
  return (
    <div className="m-6 rounded-2xl border border-warm-200 bg-white p-8 text-center shadow-sm shadow-warm-950/[0.04]">
      <h2 className="font-title text-2xl text-ink-950">
        {tString("error.title")}
      </h2>
      <p className="mt-3 text-body text-ink-600">
        {tString("error.tabCrashed")}
      </p>
      <button
        type="button"
        onClick={() => retryAfterError(error, resetErrorBoundary)}
        className="mt-6 inline-flex items-center justify-center rounded-full bg-brand px-6 py-3 text-sm font-semibold text-white transition-colors hover:bg-brand-dark focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-brand-dark focus-visible:ring-offset-2 focus-visible:ring-offset-white"
      >
        {tString("error.retry")}
      </button>
    </div>
  );
}
