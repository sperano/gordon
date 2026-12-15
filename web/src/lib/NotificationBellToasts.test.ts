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
const TOAST = 5000;

const FIRST: Notifications = {
  unread: 1,
  items: [note({ id: "11", task: "7", title: "Fix it" })],
};
const LATER = note({ id: "12", task: "8", title: "Docs", project: "wiki" });
const OPEN = note({ id: "13", task: "9", title: "Open one" });
const SECOND: Notifications = {
  unread: 3,
  items: [OPEN, LATER, ...FIRST.items],
};

function fakeApi(...answers: Notifications[]): NotificationsApi {
  return {
    load: vi.fn(async () =>
      answers.length > 1 ? answers.shift()! : answers[0],
    ),
    markRead: vi.fn(async () => 1),
  };
}

function fakeAlerts(permission: AlertPermission) {
  return {
    permission: vi.fn(() => permission),
    request: vi.fn(async () => permission),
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

async function advance(ms: number) {
  await act(() => vi.advanceTimersByTimeAsync(ms));
}

function setup(alerts: Alerts, currentTask: string | null = "9") {
  render(NotificationBell, {
    api: fakeApi(FIRST, SECOND),
    alerts,
    currentTask,
    now: () => NOW,
    go: vi.fn(),
    refreshMs: REFRESH,
    toastMs: TOAST,
  });
}

function toastTitles(): string[] {
  const stack = screen.getByRole("region", { name: "New notifications" });
  return within(stack)
    .queryAllByRole("link")
    .map((a) => a.textContent ?? "");
}

describe("NotificationBell's toasts", () => {
  it("toasts what arrived after the first read, but the open task's, without desktop alerts", async () => {
    const alerts = fakeAlerts("default");
    setup(alerts);
    await advance(0);
    expect(toastTitles()).toEqual([]);
    await advance(REFRESH);
    expect(toastTitles()).toEqual(["Docs"]);
    expect(alerts.show).not.toHaveBeenCalled();
  });

  it("toasts alongside the desktop alerts when granted", async () => {
    const alerts = fakeAlerts("granted");
    setup(alerts, null);
    await advance(0);
    await advance(REFRESH);
    expect(toastTitles()).toEqual(["Docs", "Open one"]);
    expect(alerts.show.mock.calls.map((c) => c[0])).toEqual([LATER, OPEN]);
  });

  it("drops a toast when dismissed or once its time is up, and toasts it only once", async () => {
    setup(fakeAlerts("unsupported"), null);
    await advance(0);
    await advance(REFRESH);
    await fireEvent.click(
      screen.getByRole("button", { name: "Dismiss Open one" }),
    );
    expect(toastTitles()).toEqual(["Docs"]);
    await advance(TOAST - REFRESH);
    expect(toastTitles()).toEqual(["Docs"]);
    await advance(REFRESH);
    expect(toastTitles()).toEqual([]);
  });

  it.each([
    ["below the bell", 48, "48px"],
    ["at the top once the bell is scrolled out of view", -20, "0px"],
  ])("starts the toasts %s", async (_, bottom, top) => {
    vi.spyOn(HTMLElement.prototype, "getBoundingClientRect").mockImplementation(
      function (this: HTMLElement) {
        return new DOMRect(0, 0, 0, this.classList.contains("bell") ? bottom : 0);
      },
    );
    setup(fakeAlerts("unsupported"), null);
    await advance(0);
    const stack = screen.getByRole("region", { name: "New notifications" });
    expect(stack.style.getPropertyValue("--toasts-top")).toBe("0px");
    await advance(REFRESH);
    expect(stack.style.getPropertyValue("--toasts-top")).toBe(top);
    vi.restoreAllMocks();
  });
});
