/**
 * What the registration form still needs, in the order the fields appear.
 * Country is required because currency and time zone come from it: without one
 * the venue would silently start in USD and UTC.
 */
export interface RegistrationData {
  name: string;
  business_type?: string;
  owner_name?: string;
  email?: string;
  address?: { country?: string };
}

export type RegistrationField =
  | "name"
  | "business_type"
  | "country"
  | "owner_name"
  | "email";

export function isValidEmail(email: string): boolean {
  return /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email);
}

/** Contact details come from the account, so a signed-out visitor has none yet. */
export function missingFields(
  data: RegistrationData,
  { signedIn }: { signedIn: boolean },
): RegistrationField[] {
  const missing: RegistrationField[] = [];
  if (!data.name.trim()) missing.push("name");
  if (!(data.business_type || "").trim()) missing.push("business_type");
  if (!(data.address?.country || "").trim()) missing.push("country");
  if (signedIn) {
    if (!(data.owner_name || "").trim()) missing.push("owner_name");
    if (!isValidEmail((data.email || "").trim())) missing.push("email");
  }
  return missing;
}
