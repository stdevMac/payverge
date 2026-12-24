"use client";

import { useCallback, useEffect, useState } from "react";

const STATION_EVENT = "payverge:print-station-changed";
const stationKey = (businessId: number) =>
  `payverge_print_station:${businessId}`;
// Last station stopped from the dashboard tray, so it can be started again
// there without access to printer settings.
const stoppedKey = (businessId: number) =>
  `payverge_print_station_stopped:${businessId}`;

const readPrinterId = (businessId: number, key: string): number | null => {
  if (businessId <= 0 || typeof window === "undefined") return null;
  try {
    // Privacy modes / blocked site data make the localStorage accessor itself
    // throw SecurityError; treat that as "no station armed" instead of
    // crashing every consumer (RecentPrintJobs renders through this hook).
    const parsed = Number(window.localStorage.getItem(key));
    return Number.isInteger(parsed) && parsed > 0 ? parsed : null;
  } catch {
    return null;
  }
};

const readStation = (businessId: number) =>
  readPrinterId(businessId, stationKey(businessId));
const readStopped = (businessId: number) =>
  readPrinterId(businessId, stoppedKey(businessId));

export function useBrowserPrintStation(businessId: number | null) {
  const id = businessId ?? 0;
  const [printerId, setPrinterId] = useState<number | null>(null);
  const [stoppedPrinterId, setStoppedPrinterId] = useState<number | null>(null);

  useEffect(() => {
    const sync = () => {
      setPrinterId(readStation(id));
      setStoppedPrinterId(readStopped(id));
    };
    sync();
    if (id <= 0) return;

    const onStorage = (event: StorageEvent) => {
      if (event.key === stationKey(id) || event.key === stoppedKey(id)) sync();
    };
    window.addEventListener("storage", onStorage);
    window.addEventListener(STATION_EVENT, sync);
    return () => {
      window.removeEventListener("storage", onStorage);
      window.removeEventListener(STATION_EVENT, sync);
    };
  }, [id]);

  const selectPrinter = useCallback(
    (nextPrinterId: number) => {
      if (id <= 0 || !Number.isInteger(nextPrinterId) || nextPrinterId <= 0) {
        return;
      }
      try {
        window.localStorage.setItem(stationKey(id), String(nextPrinterId));
        window.localStorage.removeItem(stoppedKey(id));
      } catch {
        return; // Storage blocked: nothing persisted, so nothing to announce.
      }
      window.dispatchEvent(new CustomEvent(STATION_EVENT));
    },
    [id],
  );

  const stopStation = useCallback(() => {
    if (id <= 0) return;
    try {
      window.localStorage.removeItem(stationKey(id));
      window.localStorage.removeItem(stoppedKey(id));
    } catch {
      return; // Storage blocked: nothing was persisted to remove.
    }
    window.dispatchEvent(new CustomEvent(STATION_EVENT));
  }, [id]);

  /** Stops the station but remembers its printer for resumeStation. */
  const pauseStation = useCallback(() => {
    const current = readStation(id);
    stopStation();
    if (current === null) return;
    try {
      window.localStorage.setItem(stoppedKey(id), String(current));
    } catch {
      return; // Storage blocked: the station is only startable from settings.
    }
    window.dispatchEvent(new CustomEvent(STATION_EVENT));
  }, [id, stopStation]);

  const resumeStation = useCallback(() => {
    const stopped = readStopped(id);
    if (stopped !== null) selectPrinter(stopped);
  }, [id, selectPrinter]);

  return {
    printerId,
    stoppedPrinterId,
    selectPrinter,
    stopStation,
    pauseStation,
    resumeStation,
  };
}
