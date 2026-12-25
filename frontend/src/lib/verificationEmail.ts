/**
 * The address a sign-up just mailed its verification link to. Kept for this
 * tab only, so /verify-email can show it without putting it in the URL.
 */
const KEY = "payverge:verification-email";

/** A corrected address; the account moves to it when its link is opened. */
const CORRECTED_KEY = "payverge:verification-email-corrected";

export function rememberVerificationEmail(email: string): void {
  try {
    window.sessionStorage.setItem(KEY, email.trim());
    window.sessionStorage.removeItem(CORRECTED_KEY);
  } catch {
    // Storage is blocked: the page asks for the address instead.
  }
}

export function rememberCorrectedEmail(email: string): void {
  try {
    window.sessionStorage.setItem(CORRECTED_KEY, email.trim());
  } catch {
    // Only a reload of this page would need it.
  }
}

export function readCorrectedEmail(): string {
  try {
    return window.sessionStorage.getItem(CORRECTED_KEY) ?? "";
  } catch {
    return "";
  }
}

export function readVerificationEmail(): string {
  try {
    return window.sessionStorage.getItem(KEY) ?? "";
  } catch {
    return "";
  }
}
