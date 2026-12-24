import { reloadPage } from "./reloadPage";

/** True for webpack/Next chunk load failures that cannot be fixed by re-mount. */
export function isChunkLoadError(error: unknown): boolean {
  if (!error || typeof error !== "object") return false;
  const err = error as { name?: string; code?: string; message?: string };
  if (err.name === "ChunkLoadError") return true;
  if (err.code === "CSS_CHUNK_LOAD_FAILED") return true;
  const msg = typeof err.message === "string" ? err.message : "";
  return /Loading (?:CSS )?chunk .+ failed/i.test(msg);
}

/**
 * Retry handler for error boundaries. React.lazy keeps a rejected import, so
 * after a chunk failure `reset()` throws the same error again and only a full
 * reload recovers. Call it from a user tap only: that cannot loop, whereas an
 * automatic reload could.
 */
export function retryAfterError(error: unknown, reset: () => void): void {
  if (isChunkLoadError(error)) {
    reloadPage();
    return;
  }
  reset();
}
