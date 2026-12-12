import { fireEvent, render, screen } from "@testing-library/svelte";
import { describe, expect, it } from "vitest";
import PriorityControl from "./PriorityControl.svelte";
import type { PriorityApi, PriorityState, TaskPriority } from "./priority";
import { thread } from "./thread.fixture";

/** An API recording each call, answering with the priority it was sent (or failing with fail). */
function api(calls: unknown[], fail?: string): PriorityApi {
  return {
    set: async (id: string, priority: TaskPriority | null) => {
      calls.push([id, priority]);
      if (fail) throw new Error(fail);
      return { id, priority };
    },
  };
}

function setup(priority: TaskPriority | null, fail?: string) {
  const calls: unknown[] = [];
  const changes: PriorityState[] = [];
  const task = { ...thread().task, priority };
  render(PriorityControl, {
    task,
    api: api(calls, fail),
    onchange: (s: PriorityState) => changes.push(s),
  });
  return { calls, changes, select: screen.getByRole("combobox", { name: "Priority" }) as HTMLSelectElement };
}

async function settle() {
  await new Promise((r) => setTimeout(r, 0));
}

describe("PriorityControl", () => {
  it("offers none and the four priorities, showing the task's", () => {
    const { select } = setup("HIGH");
    expect([...select.options].map((o) => o.textContent)).toEqual([
      "none",
      "low",
      "medium",
      "high",
      "urgent",
    ]);
    expect(select.value).toBe("HIGH");
  });

  it("shows none for a task without a priority", () => {
    expect(setup(null).select.value).toBe("");
  });

  it("sets the chosen priority and passes the answer on", async () => {
    const { calls, changes, select } = setup(null);
    await fireEvent.change(select, { target: { value: "URGENT" } });
    await settle();
    expect(calls).toEqual([["1", "URGENT"]]);
    expect(changes).toEqual([{ id: "1", priority: "URGENT" }]);
  });

  it("clears the priority with none", async () => {
    const { calls, select } = setup("LOW");
    await fireEvent.change(select, { target: { value: "" } });
    await settle();
    expect(calls).toEqual([["1", null]]);
  });

  it("says why a write failed, and keeps the task's priority", async () => {
    const { changes, select } = setup("LOW", "the task is archived: it is read-only");
    await fireEvent.change(select, { target: { value: "HIGH" } });
    await settle();
    expect(screen.getByRole("alert").textContent).toBe(
      "the task is archived: it is read-only",
    );
    expect(changes).toEqual([]);
    expect(select.value).toBe("LOW");
  });
});
