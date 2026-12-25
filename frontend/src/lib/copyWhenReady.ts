/**
 * Copy text that is still being fetched. Safari only lets a page write to the
 * clipboard while the press is being handled, so the write has to start before
 * the answer arrives, with the answer promised.
 */
export async function copyWhenReady(text: Promise<string>): Promise<void> {
  if (
    typeof ClipboardItem !== "undefined" &&
    typeof navigator.clipboard?.write === "function"
  ) {
    const blob = text.then(
      (value) => new Blob([value], { type: "text/plain" }),
    );
    // The caller hears about a failed fetch from `text` itself.
    blob.catch(() => undefined);
    try {
      await navigator.clipboard.write([
        new ClipboardItem({ "text/plain": blob }),
      ]);
      return;
    } catch {
      // Older browsers take no promise here; they allow the late write below.
    }
  }
  // Wait first: over plain http there is no clipboard at all, and the caller
  // then shows the text to copy by hand.
  const value = await text;
  await navigator.clipboard.writeText(value);
}
