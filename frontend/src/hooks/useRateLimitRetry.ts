"use client";

import { useCallback, useEffect, useRef, useState } from "react";
import { parseRetryAfterSeconds } from "@/api/bills";
import { isRefusedRead } from "@/lib/guest/guestReadMemory";

const MAX_WAIT_SECONDS = 60;

/**
 * A page the server asked to slow down (429) loads again by itself once the
 * wait it was given is over. `noteFailure` answers whether the error was that;
 * each further refusal at least doubles the wait, so a room full of phones
 * behind one address calms down instead of hammering.
 */
export function useRateLimitRetry(retry: () => void) {
  const [secondsLeft, setSecondsLeft] = useState<number | null>(null);
  const retryRef = useRef(retry);
  retryRef.current = retry;
  const refusalsRef = useRef(0);
  const mountedRef = useRef(true);
  const timerRef = useRef<ReturnType<typeof setInterval> | null>(null);

  const stop = useCallback(() => {
    if (timerRef.current) clearInterval(timerRef.current);
    timerRef.current = null;
    setSecondsLeft(null);
  }, []);

  const noteSuccess = useCallback(() => {
    refusalsRef.current = 0;
    stop();
  }, [stop]);

  const noteFailure = useCallback(
    (error: unknown): boolean => {
      if (!isRefusedRead(error)) {
        stop();
        return false;
      }
      stop();
      // The answer came after the guest left the page: nothing to load again.
      if (!mountedRef.current) return true;
      const floor = 2 ** refusalsRef.current;
      refusalsRef.current += 1;
      // The bill read throws its own error, which carries the wait.
      const asked =
        (error as { retryAfterSeconds?: number }).retryAfterSeconds ??
        parseRetryAfterSeconds(error, 5);
      const wait = Math.min(MAX_WAIT_SECONDS, Math.max(1, asked, floor));
      const until = Date.now() + wait * 1000;
      setSecondsLeft(wait);
      timerRef.current = setInterval(() => {
        // The clock, not the ticks: a phone in a pocket stops counting.
        const left = Math.ceil((until - Date.now()) / 1000);
        if (left > 0) {
          setSecondsLeft(left);
          return;
        }
        if (timerRef.current) clearInterval(timerRef.current);
        timerRef.current = null;
        setSecondsLeft(0);
        retryRef.current();
      }, 1000);
      return true;
    },
    [stop],
  );

  useEffect(() => {
    mountedRef.current = true;
    return () => {
      mountedRef.current = false;
      stop();
    };
  }, [stop]);

  return { secondsLeft, noteFailure, noteSuccess };
}
