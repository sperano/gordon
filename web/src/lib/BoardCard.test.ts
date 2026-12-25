import { render } from "@testing-library/svelte";
import { describe, expect, it } from "vitest";
import BoardCard from "./BoardCard.svelte";
import { pullRequest, summary } from "./board.fixture";
import type { TaskPriority } from "./priority";

function card(priority: TaskPriority | null) {
  return render(BoardCard, {
    task: summary({ priority }),
    parent: undefined,
    pullRequests: [],
    projectColor: "",
    showProject: false,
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
      task: summary({
        tags: [
          { name: "api", color: "#000002" },
          { name: "web", color: "#000001" },
        ],
      }),
      parent: undefined,
      pullRequests: [],
      projectColor: "",
      showProject: false,
      now: Date.parse("2026-12-06T12:00:00Z"),
      sending: false,
      ondragstart: () => {},
      ondragend: () => {},
    });
    expect(
      [...shown.container.querySelectorAll(".tag")].map((c) => c.textContent),
    ).toEqual(["api", "web"]);
  });

  it("shows no tag chip without tags", () => {
    expect(card(null).container.querySelector(".tag")).toBeNull();
  });
});

describe("BoardCard pull requests", () => {
  function withPullRequests(pullRequests: ReturnType<typeof pullRequest>[]) {
    return render(BoardCard, {
      task: summary(),
      parent: undefined,
      pullRequests,
      projectColor: "",
      showProject: false,
      now: Date.parse("2026-12-06T12:00:00Z"),
      sending: false,
      ondragstart: () => {},
      ondragend: () => {},
    });
  }

  it("links each of the task's pull requests on GitHub, in a new tab, undraggable", () => {
    const shown = withPullRequests([
      pullRequest("sperano/gordon", 66),
      pullRequest("sperano/vigie", 3),
    ]);
    const links = [...shown.container.querySelectorAll("a.pr")];
    expect(links.map((a) => [a.textContent, a.getAttribute("href")])).toEqual([
      ["sperano/gordon#66", "https://github.com/sperano/gordon/pull/66"],
      ["sperano/vigie#3", "https://github.com/sperano/vigie/pull/3"],
    ]);
    for (const a of links) {
      expect([
        a.getAttribute("target"),
        a.getAttribute("rel"),
        a.getAttribute("draggable"),
      ]).toEqual(["_blank", "noopener noreferrer", "false"]);
    }
  });

  it("shows no pull request link without one", () => {
    expect(withPullRequests([]).container.querySelector("a.pr")).toBeNull();
  });
});

describe("BoardCard project", () => {
  function withProject(showProject: boolean) {
    return render(BoardCard, {
      task: summary({ project: "vigie" }),
      parent: undefined,
      pullRequests: [],
      projectColor: "",
      showProject,
      now: Date.parse("2026-12-06T12:00:00Z"),
      sending: false,
      ondragstart: () => {},
      ondragend: () => {},
    });
  }

  it("names the task's project when asked to", () => {
    const chip = withProject(true).container.querySelector('[title="Project"]');
    expect(chip?.textContent).toBe("vigie");
  });

  it("names no project otherwise", () => {
    expect(withProject(false).container.querySelector('[title="Project"]')).toBeNull();
  });
});
