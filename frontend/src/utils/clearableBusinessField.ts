import type { UpdateBusinessRequest } from "@/api/business";

/**
 * Update payload for a business field that can be emptied. An unchanged value
 * is left out, so a tab that loaded an old value cannot write it back. The API
 * reads a blank string as "unchanged"; emptying the field needs its clear flag.
 */
export function clearableBusinessField(
  field: "logo" | "settlement_address" | "tipping_address",
  next: string | undefined,
  saved: string | undefined,
): UpdateBusinessRequest {
  const value = (next ?? "").trim();
  if (value === (saved ?? "").trim()) return {};
  return value ? { [field]: value } : { [`clear_${field}`]: true };
}
