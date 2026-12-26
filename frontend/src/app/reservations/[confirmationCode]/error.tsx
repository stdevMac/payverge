"use client";

import { useEffect } from "react";
import Link from "next/link";
import { useParams } from "next/navigation";
import { useGuestLangQuery } from "@/i18n/guestLangQuery";
import { useErrorBoundaryCopy } from "@/i18n/useErrorBoundaryCopy";
import { retryAfterError } from "@/utils/chunkLoadError";
import { logError } from "@/utils/errorLogger";

// Copy is resolved provider-free via useErrorBoundaryCopy() so this boundary
// still localizes when the GuestTranslationProvider tree has crashed.
export default function ReservationError({
  error,
  reset,
}: {
  error: Error & { digest?: string };
  reset: () => void;
}) {
  useEffect(() => {
    void logError(error, "ReservationErrorBoundary", "render", {
      digest: error.digest,
    });
  }, [error]);

  const params = useParams<{ confirmationCode?: string }>();
  const confirmationCode = params?.confirmationCode;
  const copy = useErrorBoundaryCopy();
  const langQuery = useGuestLangQuery();

  return (
    <main className="flex min-h-screen flex-col items-center justify-center gap-4 bg-warm-50 px-6 text-center">
      <h1 className="font-serif text-2xl text-ink-900">{copy.title}</h1>
      <p className="max-w-sm text-sm text-ink-600">{copy.reservationBody}</p>
      <div className="flex gap-3">
        <button
          type="button"
          onClick={() => retryAfterError(error, reset)}
          className="rounded-xl bg-brand px-5 py-2.5 text-sm font-semibold text-white"
        >
          {copy.retry}
        </button>
        {confirmationCode && (
          <Link
            href={`/reservations/${confirmationCode}${langQuery}`}
            className="rounded-xl border border-warm-200 bg-white px-5 py-2.5 text-sm font-semibold text-ink-700"
          >
            {copy.backToReservation}
          </Link>
        )}
      </div>
      {error.digest && (
        <p className="text-xs text-ink-500">
          {copy.errorCode}: {error.digest}
        </p>
      )}
    </main>
  );
}
