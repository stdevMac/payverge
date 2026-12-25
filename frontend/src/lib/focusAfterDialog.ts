/**
 * Moves the focus to where the page goes on, once the open dialog is gone. A
 * closing dialog keeps the focus inside, and then drops it on the page when the
 * control that opened it no longer exists. Does nothing when the person already
 * moved the focus somewhere else.
 */
export function focusAfterDialog(
  find: () => HTMLElement | null,
  giveUpMs = 3000,
): () => void {
  const deadline = Date.now() + giveUpMs;
  const timer = window.setInterval(() => {
    if (Date.now() > deadline) {
      window.clearInterval(timer);
      return;
    }
    if (document.querySelector('[aria-modal="true"]')) return;
    const active = document.activeElement;
    if (active && active !== document.body) {
      window.clearInterval(timer);
      return;
    }
    const target = find();
    if (!target) return;
    window.clearInterval(timer);
    target.focus();
  }, 100);
  return () => window.clearInterval(timer);
}
