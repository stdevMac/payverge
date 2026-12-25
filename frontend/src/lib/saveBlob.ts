/**
 * How long a download's object URL stays alive after the click.
 *
 * Safari reads the blob after the click has returned, and on an iPhone only
 * once the person has answered "Do you want to download?". A URL revoked in the
 * same turn, or a moment later, gives them no file at all. A minute is enough
 * and does not keep a large file for the rest of the session.
 */
export const DOWNLOAD_OBJECT_URL_TTL_MS = 60_000;

/** Save a blob as a file, through a temporary link. Browser only. */
export function saveBlob(blob: Blob, filename: string): void {
  const url = URL.createObjectURL(blob);
  try {
    const link = document.createElement("a");
    link.href = url;
    link.download = filename;
    link.rel = "noopener";
    document.body.appendChild(link);
    link.click();
    document.body.removeChild(link);
  } catch (cause) {
    URL.revokeObjectURL(url);
    throw cause;
  }
  window.setTimeout(() => URL.revokeObjectURL(url), DOWNLOAD_OBJECT_URL_TTL_MS);
}
