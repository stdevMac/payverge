/**
 * localStorage key: id of the staff member who last turned down the
 * notifications offer on this device.
 */
export const PUSH_DISMISSED_KEY = "staff_push_dismissed_by";

/**
 * Stops push notices to this browser when someone signs out, so a shared device
 * does not keep showing them. The push service then answers 404/410 for the old
 * endpoint and the server deletes its row. Best effort: it never throws and
 * never holds up a sign-out for longer than `timeoutMs`.
 */
export async function releasePushSubscription(timeoutMs = 2000): Promise<void> {
  if (typeof navigator === "undefined" || !navigator.serviceWorker) return;
  const release = async () => {
    // Signing out turned notices off, so offer them again next time.
    localStorage.removeItem(PUSH_DISMISSED_KEY);
    // Not `serviceWorker.ready`: that never resolves without a worker.
    const registration = await navigator.serviceWorker.getRegistration();
    const subscription = await registration?.pushManager?.getSubscription();
    await subscription?.unsubscribe();
  };
  let timer: ReturnType<typeof setTimeout> | undefined;
  await Promise.race([
    release().catch(() => {}),
    new Promise<void>((resolve) => {
      timer = setTimeout(resolve, timeoutMs);
    }),
  ]);
  clearTimeout(timer);
}
