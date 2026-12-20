import { act, render } from "@testing-library/svelte";
import { afterEach, describe, expect, it, vi } from "vitest";
import TaskPage from "./TaskPage.svelte";
import { FakeSource } from "./taskstream.fake";
import type { Thread, ThreadSide } from "./thread";
import { thread } from "./thread.fixture";

/** How often the clock is read in this test. */
const CLOCK_TEST_MS = 1000;

function sideOf(t: Thread): ThreadSide {
  const { entries, truncated, ...side } = t;
  void entries;
  void truncated;
  return side;
}

async function settle() {
  await act(() => new Promise((r) => setTimeout(r, 0)));
}

afterEach(() => {
  vi.useRealTimers();
});

describe("TaskPage dates", () => {
  it("counts the header's created and updated ages from the page's clock, read again every clockMs", async () => {
    vi.useFakeTimers({ toFake: ["setInterval", "clearInterval"] });
    const t = thread({
      task: { ...thread().task, createdAt: "2026-12-01T12:00:00Z", updatedAt: "2026-12-06T11:15:00Z" },
    });
    const clock = [Date.parse("2026-12-06T12:00:00Z"), Date.parse("2026-12-06T14:15:00Z")];
    const now = vi.fn(() => clock.shift()!);
    const { container } = render(TaskPage, {
      id: "1",
      load: async () => t,
      loadSide: async () => sideOf(t),
      loadEvents: async () => ({ events: [], next: null }),
      openSource: (url: string) => new FakeSource(url),
      defer: (r: () => void) => r(),
      now,
      clockMs: CLOCK_TEST_MS,
    });
    await settle();
    const dates = () => container.querySelector(".task-header .dates")?.textContent?.replace(/\s+/g, " ").trim();
    expect(dates()).toBe("created 5d ago · updated 45m ago");
    const times = [...container.querySelectorAll(".task-header .dates time")];
    expect(times.map((e) => e.getAttribute("datetime"))).toEqual(["2026-12-01T12:00:00Z", "2026-12-06T11:15:00Z"]);
    expect(times.map((e) => e.getAttribute("title"))).toEqual(["Dec 1, 2026, 12:00 UTC", "Dec 6, 2026, 11:15 UTC"]);
    await act(() => vi.advanceTimersByTime(CLOCK_TEST_MS));
    expect(dates()).toBe("created 5d ago · updated 3h ago");
  });
});
