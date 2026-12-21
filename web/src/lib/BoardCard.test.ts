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

describe("BoardCard tags", () => {
  it("shows each of the task's tags as a chip", () => {
    const shown = render(BoardCard, {
      task: summary({ tags: [{ name: "api", color: "#000002" }, { name: "web", color: "#000001" }] }),
      parent: undefined,
      projectColor: "",
      now: Date.parse("2026-12-06T12:00:00Z"),
      sending: false,
      ondragstart: () => {},
      ondragend: () => {},
    });
    expect([...shown.container.querySelectorAll(".tag")].map((c) => c.textContent)).toEqual(["api", "web"]);
  });

  it("shows no tag chip without tags", () => {
    expect(card(null).container.querySelector(".tag")).toBeNull();
  });
});
