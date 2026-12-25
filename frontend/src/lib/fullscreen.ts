/** An iPhone has no full screen for pages: Safari there leaves the call out. */
export const canUseFullscreen = (): boolean =>
  typeof document !== "undefined" &&
  typeof document.documentElement.requestFullscreen === "function";
