/**
 * AbortSignal.timeout for browser code: Chrome before 103, Firefox before 100
 * and Safari before 16 are supported but do not have it.
 */
export function timeoutSignal(ms: number): AbortSignal {
  if (typeof AbortSignal.timeout === "function") return AbortSignal.timeout(ms);
  const controller = new AbortController();
  setTimeout(() => controller.abort(), ms);
  return controller.signal;
}
