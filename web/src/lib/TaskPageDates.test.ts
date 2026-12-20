import { act, render } from "@testing-library/svelte";
import { describe, expect, it } from "vitest";
import TaskPage from "./TaskPage.svelte";
import { FakeSource } from "./taskstream.fake";
import type { Thread, ThreadSide } from "./thread";
import { thread } from "./thread.fixture";

function sideOf(t: Thread): ThreadSide {
  const { entries, truncated, ...side } = t;
  void entries;
  void truncated;
  return side;
}

async function settle() {
  await act(() => new Promise((r) => setTimeout(r, 0)));
}

describe("TaskPage dates", () => {
  it("counts the header's created and updated ages from the page's clock", async () => {
    const t = thread({
      task: { ...thread().task, createdAt: "2026-12-01T12:00:00Z", updatedAt: "2026-12-06T11:15:00Z" },
    });
    const { container } = render(TaskPage, {
      id: "1",
      load: async () => t,
      loadSide: async () => sideOf(t),
      loadEvents: async () => ({ events: [], next: null }),
      openSource: (url: string) => new FakeSource(url),
      defer: (r: () => void) => r(),
      now: () => Date.parse("2026-12-06T12:00:00Z"),
    });
    await settle();
    expect(container.querySelector(".task-header .dates")?.textContent?.replace(/\s+/g, " ").trim()).toBe(
      "created 5d ago · updated 45m ago",
    );
  });
});
