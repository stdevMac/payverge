/**
 * The address a sign-up just mailed its verification link to. Kept for this
 * tab only, so /verify-email can show it without putting it in the URL.
 */
const KEY = "payverge:verification-email";

export function rememberVerificationEmail(email: string): void {
  try {
    window.sessionStorage.setItem(KEY, email.trim());
  } catch {
    // Storage is blocked: the page asks for the address instead.
  }
}

export function readVerificationEmail(): string {
  try {
    return window.sessionStorage.getItem(KEY) ?? "";
  } catch {
    return "";
  }
}
