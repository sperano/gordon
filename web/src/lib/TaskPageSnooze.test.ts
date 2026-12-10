import { act, fireEvent, render, screen } from "@testing-library/svelte";
import { describe, expect, it, vi } from "vitest";
import TaskPage from "./TaskPage.svelte";
import { FakeSource } from "./taskstream.fake";
import type { Thread, ThreadSide } from "./thread";
import { entry, thread } from "./thread.fixture";

function sideOf(t: Thread): ThreadSide {
  const { entries, truncated, ...side } = t;
  void entries;
  void truncated;
  return side;
}

async function settle() {
  await act(() => new Promise((r) => setTimeout(r, 0)));
}

describe("TaskPage snooze", () => {
  it("shows the snooze a write answered in the header", async () => {
    const t = thread({
      task: { ...thread().task, status: "WAITING_ON_YOU", openBlockers: 1 },
    });
    const snooze = vi.fn(async () => ({
      id: "1",
      snoozedUntil: null,
      snoozedUntilUnblocked: true,
      openBlockers: 1,
    }));
    render(TaskPage, {
      id: "1",
      load: async () => t,
      loadSide: async () => sideOf(t),
      loadEvents: async () => ({ events: [], next: null }),
      openSource: (url: string) => new FakeSource(url),
      defer: (r: () => void) => r(),
      snooze: { snooze, unsnooze: vi.fn() },
    });
    await settle();
    expect(screen.queryByText("snoozed until unblocked")).toBeNull();
    await fireEvent.click(
      screen.getByRole("button", { name: "Snooze until unblocked" }),
    );
    await settle();
    expect(snooze).toHaveBeenCalledWith("1", { untilUnblocked: true });
    expect(screen.getByText("snoozed until unblocked")).toBeTruthy();
    expect(
      screen.queryByRole("button", { name: "Snooze until unblocked" }),
    ).toBeNull();
  });

  it("keeps the snooze a write answered over a side read started before it", async () => {
    const t = thread({
      task: { ...thread().task, status: "WAITING_ON_YOU", openBlockers: 1 },
    });
    const sources: FakeSource[] = [];
    const releases: (() => void)[] = [];
    const loadSide = vi.fn(
      () => new Promise<ThreadSide>((r) => releases.push(() => r(sideOf(t)))),
    );
    const snooze = vi.fn(async () => ({
      id: "1",
      snoozedUntil: null,
      snoozedUntilUnblocked: true,
      openBlockers: 1,
    }));
    render(TaskPage, {
      id: "1",
      load: async () => t,
      loadSide,
      loadEvents: async () => ({ events: [], next: null }),
      openSource: (url: string) => {
        const s = new FakeSource(url);
        sources.push(s);
        return s;
      },
      defer: (r: () => void) => r(),
      snooze: { snooze, unsnooze: vi.fn() },
    });
    await settle();
    await act(() =>
      sources[sources.length - 1].emit(
        "entry",
        entry(9, {
          source: "gordon",
          kind: "run_event",
          detail: "started",
          ref: "vik-1001-impl",
          body: "",
        }),
      ),
    );
    expect(loadSide).toHaveBeenCalledTimes(1);
    await fireEvent.click(
      screen.getByRole("button", { name: "Snooze until unblocked" }),
    );
    await settle();
    await act(() => releases[0]());
    await settle();
    expect(screen.getByText("snoozed until unblocked")).toBeTruthy();
    expect(loadSide).toHaveBeenCalledTimes(2);
  });
});
