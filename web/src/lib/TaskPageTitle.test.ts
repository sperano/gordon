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

describe("TaskPage title", () => {
  it("shows the title a write answered in the header", async () => {
    const t = thread({ task: { ...thread().task, title: "Old title" } });
    const edit = vi.fn(async (id: string, title: string) => ({ id, title }));
    render(TaskPage, {
      id: "1",
      load: async () => t,
      loadSide: async () => sideOf(t),
      loadEvents: async () => ({ events: [], next: null }),
      openSource: (url: string) => new FakeSource(url),
      defer: (r: () => void) => r(),
      titles: { edit },
    });
    await settle();
    await fireEvent.click(screen.getByRole("button", { name: "Old title" }));
    await fireEvent.input(screen.getByRole("textbox", { name: "Title" }), { target: { value: "New title" } });
    await fireEvent.submit(screen.getByRole("form", { name: "Edit the title" }));
    await settle();
    expect(edit).toHaveBeenCalledWith("1", "New title");
    expect(screen.getByRole("button", { name: "New title" })).toBeTruthy();
  });
});
