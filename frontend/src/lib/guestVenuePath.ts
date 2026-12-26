/** The venue page, or the instance home, in the language the guest is reading. */
export function guestVenuePath(
  customUrl: string | undefined,
  language: string,
): string {
  const path = customUrl ? `/b/${encodeURIComponent(customUrl)}` : "/";
  return `${path}?lang=${encodeURIComponent(language)}`;
}
