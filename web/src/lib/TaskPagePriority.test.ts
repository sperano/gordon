import { act, fireEvent, render, screen } from "@testing-library/svelte";
import { describe, expect, it, vi } from "vitest";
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

describe("TaskPage priority", () => {
  it("shows the priority a write answered in the header", async () => {
    const t = thread({ task: { ...thread().task, priority: "NORMAL" } });
    const set = vi.fn(async () => ({ id: "1", priority: "HIGH" as const }));
    render(TaskPage, {
      id: "1",
      load: async () => t,
      loadSide: async () => sideOf(t),
      loadEvents: async () => ({ events: [], next: null }),
      openSource: (url: string) => new FakeSource(url),
      defer: (r: () => void) => r(),
      priority: { set },
    });
    await settle();
    expect(screen.getByText("priority normal")).toBeTruthy();
    await fireEvent.change(screen.getByRole("combobox", { name: "Priority" }), {
      target: { value: "HIGH" },
    });
    await settle();
    expect(set).toHaveBeenCalledWith("1", "HIGH");
    expect(screen.getByText("priority high")).toBeTruthy();
    expect((screen.getByRole("combobox", { name: "Priority" }) as HTMLSelectElement).value).toBe("HIGH");
  });
});
