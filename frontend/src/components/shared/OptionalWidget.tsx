"use client";

import type { ReactNode } from "react";
import { ErrorBoundary } from "react-error-boundary";
import { logError } from "@/utils/errorLogger";

/**
 * Contains a failure of an optional extra (such as the AI waiter bubble), so
 * a lost chunk hides the extra instead of replacing the page.
 */
export default function OptionalWidget({
  name,
  children,
}: {
  name: string;
  children: ReactNode;
}) {
  return (
    <ErrorBoundary
      fallback={null}
      onError={(error) =>
        void logError(
          error instanceof Error ? error : String(error),
          name,
          "render",
        )
      }
    >
      {children}
    </ErrorBoundary>
  );
}
