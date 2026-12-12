import { render } from "@testing-library/svelte";
import { describe, expect, it } from "vitest";
import BoardCard from "./BoardCard.svelte";
import { summary } from "./board.fixture";
import type { TaskPriority } from "./priority";

function card(priority: TaskPriority | null) {
  return render(BoardCard, {
    task: summary({ priority }),
    parent: undefined,
    projectColor: "",
    now: Date.parse("2026-12-06T12:00:00Z"),
    sending: false,
    ondragstart: () => {},
    ondragend: () => {},
  });
}

describe("BoardCard priority", () => {
  it("shows the task's priority as a chip in its tone", () => {
    const chip = card("HIGH").container.querySelector('[title="Priority"]');
    expect(chip?.textContent).toBe("high");
    expect(chip?.classList.contains("warning")).toBe(true);
  });

  it("shows no priority chip without one", () => {
    expect(card(null).container.querySelector('[title="Priority"]')).toBeNull();
  });
});
