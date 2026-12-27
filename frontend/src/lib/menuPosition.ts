const GAP_PX = 4;
export const WINDOW_MARGIN_PX = 8;

/**
 * Where a menu fixed to the window goes: under its button, above it when there
 * is no room below, and always inside the window.
 */
export function menuTop(
  trigger: { top: number; bottom: number },
  menuHeight: number,
  gap = GAP_PX,
): number {
  const lowest = window.innerHeight - WINDOW_MARGIN_PX - menuHeight;
  const below = trigger.bottom + gap;
  if (below <= lowest) return below;
  const above = trigger.top - gap - menuHeight;
  return above >= WINDOW_MARGIN_PX ? above : Math.max(WINDOW_MARGIN_PX, lowest);
}
