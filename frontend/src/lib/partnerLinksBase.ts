import type { ExternalPartnerLink } from "@/api/delivery";

/**
 * What a save sends next to its partner links, so the server can tell this
 * window's changes from links added, edited or removed in another one.
 *
 * `failed` holds the links of saves that failed. They may have arrived, so
 * nothing is certain about the stored rows: a blank name marks every link as
 * edited here (see MergeExternalPartnerLinks in partner_links_merge.go).
 */
export function partnerLinksBase(
  saved: ExternalPartnerLink[],
  failed?: ExternalPartnerLink[] | null,
): ExternalPartnerLink[] {
  if (!failed) return saved;
  return [...saved, ...failed].map((link) => ({ ...link, name: "" }));
}
