import type { Notification } from "./notifications";

/** A notification: unread, task 7 waiting on the owner, over's fields replacing the defaults. */
export function note(over: Partial<Notification> = {}): Notification {
  return {
    id: "1",
    task: "7",
    title: "Fix it",
    project: "gordon",
    kind: "WAITING_ON_YOU",
    at: "2026-12-11T08:00:00Z",
    readAt: null,
    ...over,
  };
}
