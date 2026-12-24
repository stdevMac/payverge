import { getPublicConfig } from "@/config/publicConfig";
import { useCallback, useEffect, useRef, useState } from "react";
import { axiosInstance } from "@/api/index";

// Runtime public config (window.__PAYVERGE_ENV__), read lazily.
const vapidPublicKey = () => getPublicConfig().vapidPublicKey;

function urlBase64ToUint8Array(base64String: string): Uint8Array<ArrayBuffer> {
  const padding = "=".repeat((4 - (base64String.length % 4)) % 4);
  const base64 = (base64String + padding).replace(/-/g, "+").replace(/_/g, "/");
  const rawData = window.atob(base64);
  const buffer = new ArrayBuffer(rawData.length);
  const view = new Uint8Array(buffer);
  for (let i = 0; i < rawData.length; i++) {
    view[i] = rawData.charCodeAt(i);
  }
  return view;
}

export function usePushSubscription(businessId: number) {
  const [isSubscribed, setIsSubscribed] = useState(false);
  const [isSupported, setIsSupported] = useState(false);
  const [isSubscribing, setIsSubscribing] = useState(false);
  const inFlight = useRef(false);

  useEffect(() => {
    // An install without VAPID keys cannot send pushes, so it offers none.
    setIsSupported(
      Boolean(vapidPublicKey()) &&
        "serviceWorker" in navigator &&
        "PushManager" in window,
    );
  }, []);

  useEffect(() => {
    if (!isSupported || !businessId) return;
    let cancelled = false;
    void (async () => {
      const reg = await navigator.serviceWorker.ready;
      const sub = await reg.pushManager.getSubscription();
      if (cancelled) return;
      setIsSubscribed(!!sub);
      if (!sub) return;
      // On a shared device the browser's subscription can belong to whoever
      // used it before, so ask whether it is registered for this person.
      const res = await axiosInstance.get<{
        subscriptions: { endpoint: string }[] | null;
      }>("/inside/push-subscriptions");
      if (cancelled) return;
      setIsSubscribed(
        (res.data.subscriptions ?? []).some((s) => s.endpoint === sub.endpoint),
      );
    })().catch(() => {
      // Unknown, not unsubscribed: keep what the browser says.
    });
    return () => {
      cancelled = true;
    };
  }, [isSupported, businessId]);

  /** Rejects when the browser or the server refuses; callers show the error. */
  const subscribe = useCallback(async () => {
    if (!isSupported || inFlight.current) return;
    inFlight.current = true;
    setIsSubscribing(true);
    try {
      const reg = await navigator.serviceWorker.register("/sw.js");
      // Offered only when this person has no subscription here, so an existing
      // one is somebody else's. Reusing its endpoint would show both their
      // notices; dropping it gives this person a new one.
      await (await reg.pushManager.getSubscription())?.unsubscribe();
      const sub = await reg.pushManager.subscribe({
        userVisibleOnly: true,
        applicationServerKey: urlBase64ToUint8Array(vapidPublicKey()),
      });
      const key = sub.toJSON();
      try {
        await axiosInstance.post("/inside/push-subscriptions", {
          business_id: businessId,
          endpoint: key.endpoint,
          p256dh_key: key.keys?.p256dh,
          auth_key: key.keys?.auth,
          user_agent: navigator.userAgent,
        });
      } catch (error) {
        // The server does not know this device. Drop the browser side too, or
        // the next visit reads it as subscribed and never offers a retry.
        await sub.unsubscribe().catch(() => false);
        throw error;
      }
      setIsSubscribed(true);
    } finally {
      inFlight.current = false;
      setIsSubscribing(false);
    }
  }, [isSupported, businessId]);

  return { isSupported, isSubscribed, isSubscribing, subscribe };
}
