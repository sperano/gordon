import { afterEach, describe, expect, it, vi } from "vitest";
import type { Fetch } from "./api";
import {
  alertTitle,
  arrivedAfter,
  bellLabel,
  browserAlerts,
  kindLabel,
  latestId,
  MARK_NOTIFICATIONS_READ,
  notificationsApi,
  NOTIFICATIONS_QUERY,
  unreadOf,
  unreadPastList,
} from "./notifications";
import { note } from "./notifications.fixture";

/** A fetch answering data, recording each request's body. */
function answering(data: unknown, bodies: unknown[]): Fetch {
  return async (_input, init) => {
    bodies.push(JSON.parse(init.body as string));
    return new Response(JSON.stringify({ data }), { status: 200 });
  };
}

describe("notificationsApi", () => {
  it("reads the notifications", async () => {
    const bodies: unknown[] = [];
    const notes = { unread: 1, items: [note()] };
    expect(
      await notificationsApi(
        answering({ notifications: notes }, bodies),
      ).load(),
    ).toEqual(notes);
    expect(bodies).toEqual([{ query: NOTIFICATIONS_QUERY, variables: {} }]);
  });

  it.each([
    [undefined, null],
    ["7", "7"],
  ])("marks read up to an id, of task %s", async (task, sent) => {
    const bodies: unknown[] = [];
    expect(
      await notificationsApi(
        answering({ markNotificationsRead: 2 }, bodies),
      ).markRead("9", task),
    ).toBe(2);
    expect(bodies).toEqual([
      { query: MARK_NOTIFICATIONS_READ, variables: { upTo: "9", task: sent } },
    ]);
  });
});

describe("notification helpers", () => {
  it("labels each kind", () => {
    expect(kindLabel("WAITING_ON_YOU")).toBe("Waiting on you");
    expect(kindLabel("READY_TO_MERGE")).toBe("Ready to merge");
    expect(alertTitle(note({ kind: "READY_TO_MERGE" }))).toBe(
      "Ready to merge: Fix it",
    );
  });

  it("finds the latest id numerically, 0 for none", () => {
    expect(
      latestId([note({ id: "9" }), note({ id: "10" }), note({ id: "2" })]),
    ).toBe(10);
    expect(latestId([])).toBe(0);
  });

  it("lists the unread items after an id, oldest first", () => {
    const items = [
      note({ id: "12" }),
      note({ id: "11", readAt: "2026-12-11T09:00:00Z" }),
      note({ id: "10" }),
      note({ id: "9" }),
    ];
    expect(arrivedAfter(items, 9).map((n) => n.id)).toEqual(["10", "12"]);
    expect(arrivedAfter(items, 12)).toEqual([]);
  });

  it("tells whether a task has an unread item", () => {
    const items = [
      note({ task: "7", readAt: "2026-12-11T09:00:00Z" }),
      note({ task: "8" }),
    ];
    expect(unreadOf(items, "7")).toBe(false);
    expect(unreadOf(items, "8")).toBe(true);
    expect(unreadOf(items, "9")).toBe(false);
  });

  it("tells whether unread lie past the list's end", () => {
    const items = [note({ readAt: "2026-12-11T09:00:00Z" }), note()];
    expect(unreadPastList({ unread: 1, items })).toBe(false);
    expect(unreadPastList({ unread: 2, items })).toBe(true);
    expect(unreadPastList({ unread: 0, items: [] })).toBe(false);
  });

  it("names the bell with its unread count", () => {
    expect(bellLabel(0)).toBe("Notifications");
    expect(bellLabel(3)).toBe("Notifications, 3 unread");
  });
});

describe("browserAlerts", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("is unsupported without the Notification API", async () => {
    expect("Notification" in window).toBe(false);
    expect(browserAlerts.permission()).toBe("unsupported");
    expect(await browserAlerts.request()).toBe("unsupported");
  });

  it("reads the browser's permission and shows an alert tagged by task that opens it", async () => {
    const shown: {
      title: string;
      options: NotificationOptions;
      alert: { onclick: (() => void) | null; close: () => void };
    }[] = [];
    class FakeNotification {
      static permission = "granted";
      static requestPermission = vi.fn(async () => "denied");
      onclick: (() => void) | null = null;
      close = vi.fn();
      constructor(title: string, options: NotificationOptions) {
        shown.push({ title, options, alert: this });
      }
    }
    vi.stubGlobal("Notification", FakeNotification);
    expect(browserAlerts.permission()).toBe("granted");
    expect(await browserAlerts.request()).toBe("denied");
    const focus = vi.spyOn(window, "focus").mockImplementation(() => {});
    const opened = vi.fn();
    browserAlerts.show(note({ kind: "READY_TO_MERGE" }), opened);
    expect(shown.map((s) => [s.title, s.options])).toEqual([
      ["Ready to merge: Fix it", { body: "gordon", tag: "gordon-task-7" }],
    ]);
    shown[0].alert.onclick?.();
    expect(opened).toHaveBeenCalledTimes(1);
    expect(focus).toHaveBeenCalledTimes(1);
    expect(shown[0].alert.close).toHaveBeenCalledTimes(1);
  });
});
