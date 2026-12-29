import { fireEvent, render, screen } from "@testing-library/svelte";
import { describe, expect, it } from "vitest";
import PriorityControl from "./PriorityControl.svelte";
import type { PriorityApi, PriorityState, TaskPriority } from "./priority";
import { thread } from "./thread.fixture";

/** An API recording each call, answering with the priority it was sent (or failing with fail). */
function api(calls: unknown[], fail?: string): PriorityApi {
  return {
    set: async (id: string, priority: TaskPriority) => {
      calls.push([id, priority]);
      if (fail) throw new Error(fail);
      return { id, priority };
    },
  };
}

function setup(priority: TaskPriority | undefined, fail?: string) {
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
  it("offers the four priorities and no none, showing the task's", () => {
    const { select } = setup("HIGH");
    expect([...select.options].map((o) => o.textContent)).toEqual([
      "low",
      "normal",
      "high",
      "urgent",
    ]);
    expect(select.value).toBe("HIGH");
  });

  it("shows normal for a task whose priority was not read", () => {
    expect(setup(undefined).select.value).toBe("NORMAL");
  });

  it("sets the chosen priority and passes the answer on", async () => {
    const { calls, changes, select } = setup("NORMAL");
    await fireEvent.change(select, { target: { value: "URGENT" } });
    await settle();
    expect(calls).toEqual([["1", "URGENT"]]);
    expect(changes).toEqual([{ id: "1", priority: "URGENT" }]);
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
