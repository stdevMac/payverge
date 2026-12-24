/**
 * The link of a staff document as a full http(s) URL, like the backend stores it.
 * An address typed without a scheme ("example.com/x") would open inside this app,
 * so it gets https://. Empty stays empty; null means it is not a web link.
 */
export function normalizeDocumentLink(raw: string): string | null {
  const typed = raw.trim();
  if (!typed) return "";
  const hasScheme = typed.includes("://");
  const link = hasScheme ? typed : `https://${typed}`;
  try {
    const url = new URL(link);
    if (!["http:", "https:"].includes(url.protocol)) return null;
    if (url.username || url.password) return null;
    if (!hasScheme && !url.hostname.includes(".")) return null; // a word, not an address
    return link;
  } catch {
    return null;
  }
}
