// The owner's notifications: a task entering a status that needs the
// owner (waiting on you, ready to merge), read by the header's bell. The
// ones that arrive while a tab is open show as toasts in the page (toasts.ts)
// and, while the browser allows it, as desktop alerts.
import { graphql, type Fetch } from "./api";

export const NOTIFICATIONS_QUERY = `query Notifications {
  notifications { unread items { id task title project kind at readAt } }
}`;

export const MARK_NOTIFICATIONS_READ = `mutation MarkNotificationsRead($upTo: ID!, $task: ID) {
  markNotificationsRead(upTo: $upTo, task: $task)
}`;

export type NotificationKind = "WAITING_ON_YOU" | "READY_TO_MERGE";

export interface Notification {
  id: string;
  /** The task's Gordon id. */
  task: string;
  title: string;
  project: string;
  kind: NotificationKind;
  at: string;
  readAt: string | null;
}

export interface Notifications {
  /** Unread in all, also past the list's end. */
  unread: number;
  /** The latest ones, newest first. */
  items: Notification[];
}

export interface NotificationsApi {
  load: () => Promise<Notifications>;
  /** Marks read the unread ones up to id upTo, only task's when given. */
  markRead: (upTo: string, task?: string) => Promise<number>;
}

export function notificationsApi(fetchFn: Fetch): NotificationsApi {
  return {
    load: async () =>
      (
        await graphql<{ notifications: Notifications }>(
          fetchFn,
          NOTIFICATIONS_QUERY,
        )
      ).notifications,
    markRead: async (upTo, task) =>
      (
        await graphql<{ markNotificationsRead: number }>(
          fetchFn,
          MARK_NOTIFICATIONS_READ,
          {
            upTo,
            task: task ?? null,
          },
        )
      ).markNotificationsRead,
  };
}

const KIND_LABELS: Record<NotificationKind, string> = {
  WAITING_ON_YOU: "Waiting on you",
  READY_TO_MERGE: "Ready to merge",
};

export function kindLabel(kind: NotificationKind): string {
  return KIND_LABELS[kind];
}

/** The highest id among items, 0 for none: ids are positive integers. */
export function latestId(items: Notification[]): number {
  return items.reduce((top, n) => Math.max(top, Number(n.id)), 0);
}

/** The unread items after id seen, oldest first: the ones to alert. */
export function arrivedAfter(
  items: Notification[],
  seen: number,
): Notification[] {
  return items
    .filter((n) => n.readAt === null && Number(n.id) > seen)
    .reverse();
}

/** Whether task has an unread item. */
export function unreadOf(items: Notification[], task: string): boolean {
  return items.some((n) => n.task === task && n.readAt === null);
}

/** Whether some unread lie past the list's end: the count holds more
 * than the list shows. */
export function unreadPastList(notes: Notifications): boolean {
  return notes.unread > notes.items.filter((n) => n.readAt === null).length;
}

/** The bell's accessible name: its unread count when there is one. */
export function bellLabel(unread: number): string {
  return unread > 0 ? `Notifications, ${unread} unread` : "Notifications";
}

/** What the browser lets a page do with desktop alerts. */
export type AlertPermission = NotificationPermission | "unsupported";

/** Desktop alerts, through the browser's Notification API (a fake in tests). */
export interface Alerts {
  permission: () => AlertPermission;
  /** Asks the owner; called from a click, as browsers require. */
  request: () => Promise<AlertPermission>;
  /** Shows one alert; onclick opens its task. */
  show: (n: Notification, onclick: () => void) => void;
}

/** The desktop alert's title: the kind, then the task. */
export function alertTitle(n: Notification): string {
  return `${kindLabel(n.kind)}: ${n.title}`;
}

export const browserAlerts: Alerts = {
  permission: () =>
    "Notification" in window ? Notification.permission : "unsupported",
  request: async () =>
    "Notification" in window ? Notification.requestPermission() : "unsupported",
  show: (n, onclick) => {
    // The tag replaces an earlier alert of the same task.
    const alert = new Notification(alertTitle(n), {
      body: n.project,
      tag: `gordon-task-${n.task}`,
    });
    alert.onclick = () => {
      window.focus();
      onclick();
      alert.close();
    };
  },
};
