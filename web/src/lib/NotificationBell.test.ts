import {
  act,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/svelte";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import NotificationBell from "./NotificationBell.svelte";
import type {
  AlertPermission,
  Alerts,
  Notifications,
  NotificationsApi,
} from "./notifications";
import { note } from "./notifications.fixture";

const NOW = Date.parse("2026-12-11T10:00:00Z");
const REFRESH = 1000;

const TWO: Notifications = {
  unread: 1,
  items: [
    note({
      id: "12",
      task: "8",
      title: "Docs",
      project: "wiki",
      kind: "READY_TO_MERGE",
      at: "2026-12-11T09:55:00Z",
    }),
    note({ id: "11", readAt: "2026-12-11T09:00:00Z" }),
  ],
};

/** An api answering each of answers in turn, then the last one again. */
function fakeApi(
  ...answers: (Notifications | Error)[]
): NotificationsApi & { markRead: ReturnType<typeof vi.fn> } {
  return {
    load: vi.fn(async () => {
      const next = answers.length > 1 ? answers.shift()! : answers[0];
      if (next instanceof Error) {
        throw next;
      }
      return next;
    }),
    markRead: vi.fn(async () => 1),
  };
}

function fakeAlerts(
  permission: AlertPermission,
  granted: AlertPermission = "granted",
) {
  return {
    permission: vi.fn(() => permission),
    request: vi.fn(async () => granted),
    show: vi.fn(),
  } satisfies Alerts;
}

beforeEach(() => {
  vi.useFakeTimers();
  Object.defineProperty(document, "visibilityState", {
    configurable: true,
    get: () => "visible",
  });
});

afterEach(() => {
  vi.useRealTimers();
});

async function settle() {
  await act(() => vi.advanceTimersByTimeAsync(0));
}

function setup(
  api: NotificationsApi,
  alerts: Alerts = fakeAlerts("unsupported"),
  currentTask: string | null = null,
) {
  const go = vi.fn();
  render(NotificationBell, {
    api,
    alerts,
    currentTask,
    now: () => NOW,
    go,
    refreshMs: REFRESH,
  });
  return go;
}

describe("NotificationBell", () => {
  it("counts the unread in its name and lists the latest, the unread in bold, when opened", async () => {
    setup(fakeApi(TWO));
    await settle();
    const bell = screen.getByRole("button", {
      name: "Notifications, 1 unread",
    });
    expect(bell.textContent?.replace(/\s+/g, "")).toBe("🔔1");
    expect(bell.getAttribute("aria-expanded")).toBe("false");
    expect(screen.queryByRole("region", { name: "Notifications" })).toBeNull();
    await fireEvent.click(bell);
    expect(bell.getAttribute("aria-expanded")).toBe("true");
    const panel = screen.getByRole("region", { name: "Notifications" });
    const items = within(panel).getAllByRole("listitem");
    expect(
      items.map((li) => [
        li.querySelector("a")?.getAttribute("href"),
        li.textContent?.trim(),
        li.className.includes("unread"),
      ]),
    ).toEqual([
      ["/tasks/8", "Docs Ready to merge · wiki · 5m ago", true],
      ["/tasks/7", "Fix it Waiting on you · gordon · 2h ago", false],
    ]);
  });

  it("has no count and says nothing came yet without notifications", async () => {
    setup(fakeApi({ unread: 0, items: [] }));
    await settle();
    const bell = screen.getByRole("button", { name: "Notifications" });
    expect(bell.querySelector(".count")).toBeNull();
    await fireEvent.click(bell);
    expect(screen.getByText("Nothing yet.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Mark all read" })).toBeNull();
  });

  it("marks all read up to the latest listed, then reads again", async () => {
    const api = fakeApi(TWO, {
      unread: 0,
      items: TWO.items.map((n) => ({ ...n, readAt: n.readAt ?? "x" })),
    });
    setup(api);
    await settle();
    await fireEvent.click(
      screen.getByRole("button", { name: "Notifications, 1 unread" }),
    );
    await fireEvent.click(
      screen.getByRole("button", { name: "Mark all read" }),
    );
    await settle();
    expect(api.markRead.mock.calls).toEqual([["12", undefined]]);
    expect(api.load).toHaveBeenCalledTimes(2);
    expect(screen.getByRole("button", { name: "Notifications" })).toBeTruthy();
  });

  it("marks the open task's unread read, and nothing for a task without unread", async () => {
    const api = fakeApi(TWO, { unread: 0, items: [] });
    setup(api, undefined, "8");
    await settle();
    expect(api.markRead.mock.calls).toEqual([["12", "8"]]);
    expect(api.load).toHaveBeenCalledTimes(2);

    const other = fakeApi(TWO);
    setup(other, undefined, "7");
    await settle();
    expect(other.markRead).not.toHaveBeenCalled();
  });

  it("marks the open task once per latest notification, though it stays unread", async () => {
    const api = fakeApi(TWO, TWO, {
      unread: 1,
      items: [note({ id: "13", task: "8" }), ...TWO.items],
    });
    setup(api, undefined, "8");
    await settle();
    expect(api.markRead.mock.calls).toEqual([["12", "8"]]);
    await act(() => vi.advanceTimersByTimeAsync(REFRESH));
    expect(api.markRead.mock.calls).toEqual([
      ["12", "8"],
      ["13", "8"],
    ]);
    await act(() => vi.advanceTimersByTimeAsync(REFRESH));
    expect(api.markRead).toHaveBeenCalledTimes(2);
  });

  it("reads again every refresh while visible, and alerts only what arrived after the first read", async () => {
    const later = note({ id: "13", task: "9", title: "New" });
    const api = fakeApi(TWO, { unread: 2, items: [later, ...TWO.items] });
    const alerts = fakeAlerts("granted");
    const go = setup(api, alerts);
    await settle();
    expect(alerts.show).not.toHaveBeenCalled();
    await act(() => vi.advanceTimersByTimeAsync(REFRESH));
    expect(api.load).toHaveBeenCalledTimes(2);
    expect(alerts.show.mock.calls.map((c) => c[0])).toEqual([later]);
    alerts.show.mock.calls[0][1]();
    expect(go).toHaveBeenCalledWith("/tasks/9");
    await act(() => vi.advanceTimersByTimeAsync(REFRESH));
    expect(alerts.show).toHaveBeenCalledTimes(1);
    expect(
      screen.getByRole("button", { name: "Notifications, 2 unread" }),
    ).toBeTruthy();
  });

  it("alerts nothing unless the browser granted alerts", async () => {
    const api = fakeApi(TWO, {
      unread: 2,
      items: [note({ id: "13" }), ...TWO.items],
    });
    const alerts = fakeAlerts("default");
    setup(api, alerts);
    await settle();
    await act(() => vi.advanceTimersByTimeAsync(REFRESH));
    expect(alerts.show).not.toHaveBeenCalled();
  });

  it("asks for desktop alerts from a click, and says when they are blocked", async () => {
    const alerts = fakeAlerts("default", "denied");
    setup(fakeApi(TWO), alerts);
    await settle();
    await fireEvent.click(
      screen.getByRole("button", { name: "Notifications, 1 unread" }),
    );
    expect(alerts.request).not.toHaveBeenCalled();
    await fireEvent.click(
      screen.getByRole("button", { name: "Enable desktop alerts" }),
    );
    await settle();
    expect(alerts.request).toHaveBeenCalledTimes(1);
    expect(
      screen.queryByRole("button", { name: "Enable desktop alerts" }),
    ).toBeNull();
    expect(
      screen.getByText("Desktop alerts are blocked in this browser."),
    ).toBeTruthy();
  });

  it("offers nothing about alerts once granted or where unsupported", async () => {
    for (const permission of ["granted", "unsupported"] as const) {
      setup(fakeApi(TWO), fakeAlerts(permission));
    }
    await settle();
    for (const bell of screen.getAllByRole("button", {
      name: "Notifications, 1 unread",
    })) {
      await fireEvent.click(bell);
    }
    expect(
      screen.queryByRole("button", { name: "Enable desktop alerts" }),
    ).toBeNull();
    expect(
      screen.queryByText("Desktop alerts are blocked in this browser."),
    ).toBeNull();
  });

  it("keeps the last list and says a read failed", async () => {
    setup(fakeApi(TWO, new Error("down")));
    await settle();
    await act(() => vi.advanceTimersByTimeAsync(REFRESH));
    await fireEvent.click(
      screen.getByRole("button", { name: "Notifications, 1 unread" }),
    );
    const panel = screen.getByRole("region", { name: "Notifications" });
    expect(within(panel).getByText("notifications not read")).toBeTruthy();
    expect(within(panel).getAllByRole("listitem")).toHaveLength(2);
  });

  it("closes on Escape", async () => {
    setup(fakeApi(TWO));
    await settle();
    await fireEvent.click(
      screen.getByRole("button", { name: "Notifications, 1 unread" }),
    );
    await fireEvent.keyDown(window, { key: "Escape" });
    expect(screen.queryByRole("region", { name: "Notifications" })).toBeNull();
  });
});
