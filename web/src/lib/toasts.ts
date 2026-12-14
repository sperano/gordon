// The in-page toasts: a notification that arrives while a tab is open
// shows for a while in the page's corner, whatever the browser allows of
// desktop alerts.
import type { Notification } from "./notifications";

/** How long a toast stays when nothing holds it. */
export const TOAST_MS = 8000;

/** The most toasts on screen: a burst keeps its latest ones. */
export const MAX_TOASTS = 3;

/** shown with arrived after it, minus the open task's (its page already
 * says it) and those already shown, keeping the latest max. */
export function addToasts(
  shown: Notification[],
  arrived: Notification[],
  openTask: string | null,
  max: number = MAX_TOASTS,
): Notification[] {
  const ids = new Set(shown.map((n) => n.id));
  const fresh = arrived.filter((n) => n.task !== openTask && !ids.has(n.id));
  return [...shown, ...fresh].slice(-max);
}

/** shown without the toast id. */
export function dropToast(shown: Notification[], id: string): Notification[] {
  return shown.filter((n) => n.id !== id);
}
