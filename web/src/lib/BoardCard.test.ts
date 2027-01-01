import { fireEvent, render, screen } from "@testing-library/svelte";
import { describe, expect, it, vi } from "vitest";
import BoardCard from "./BoardCard.svelte";
import { pullRequest, summary } from "./board.fixture";
import { projectDefaults } from "./boardaction";
import { OPTIONS } from "./newtask.fixture";
import type { PlanningActivity } from "./planning";
import type { TaskPriority } from "./priority";

function card(priority: TaskPriority | undefined) {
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

  it("shows normal, the default priority, as a chip", () => {
    const chip = card("NORMAL").container.querySelector('[title="Priority"]');
    expect(chip?.textContent).toBe("normal");
    expect(chip?.classList.contains("info")).toBe(true);
  });

  it("shows no priority chip when the read did not select it", () => {
    expect(card(undefined).container.querySelector('[title="Priority"]')).toBeNull();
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
    expect(card(undefined).container.querySelector(".tag")).toBeNull();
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

describe("BoardCard planning and actions", () => {
  const planning = (state: PlanningActivity["state"]): PlanningActivity => ({
    state,
    reason: null,
    requestedAt: "2026-12-06T10:00:00Z",
    updatedAt: "2026-12-06T10:00:00Z",
    baseRevision: 0,
  });

  it("shows no badge for a request under way: its lane says it", () => {
    const shown = render(BoardCard, {
      task: summary({ status: "BACKLOG" }),
      parent: undefined,
      pullRequests: [],
      projectColor: "",
      showProject: false,
      now: Date.parse("2026-12-06T12:00:00Z"),
      sending: false,
      planning: planning("PLANNING"),
      ondragstart: () => {},
      ondragend: () => {},
    });
    expect(shown.container.querySelector(".chip")?.textContent).toBeUndefined();
  });

  it("names a Queued task's open blocker as its badge, in full in its tooltip", () => {
    const shown = render(BoardCard, {
      task: summary({ status: "QUEUED" }),
      parent: undefined,
      pullRequests: [],
      projectColor: "",
      showProject: false,
      now: Date.parse("2026-12-06T12:00:00Z"),
      sending: false,
      blocker: { id: "9", title: "Foundation" },
      ondragstart: () => {},
      ondragend: () => {},
    });
    const badge = shown.container.querySelector(".chip.warning");
    expect(badge?.getAttribute("title")).toBe("Blocked by Foundation");
    expect(badge?.textContent).toBe("Blocked by Foundation");
  });

  it("shows the resolved agent, effort and resources, the project's default without an override", () => {
    const defaults = projectDefaults([
      {
        project: "gordon",
        defaultAgent: "claude-opus",
        defaultMode: "DO",
        defaultEffort: "high",
        modes: ["DO"],
        opsTargets: [],
        defaultAutoMerge: false,
        agents: [],
        cores: [{ name: "standard", cores: 2, default: true }],
        memory: [{ name: "standard", memory: "8Gi", default: true }],
      },
    ]);
    const shown = render(BoardCard, {
      task: summary({ project: "gordon" }),
      parent: undefined,
      pullRequests: [],
      projectColor: "",
      showProject: false,
      now: Date.parse("2026-12-06T12:00:00Z"),
      sending: false,
      defaults,
      ondragstart: () => {},
      ondragend: () => {},
    });
    expect(shown.container.querySelector(".resolved")?.textContent).toBe("claude-opus · high · 2 cores · 8Gi");
  });

  it("offers Plan and Dispatch for a saved idea, each sending at once", async () => {
    const onplan = vi.fn();
    const onstart = vi.fn();
    render(BoardCard, {
      task: summary({ status: "BACKLOG", title: "Improve search" }),
      parent: undefined,
      pullRequests: [],
      projectColor: "",
      showProject: false,
      now: Date.parse("2026-12-06T12:00:00Z"),
      sending: false,
      defaults: projectDefaults(OPTIONS),
      onplan,
      onstart,
      ondragstart: () => {},
      ondragend: () => {},
    });
    await fireEvent.click(screen.getByRole("button", { name: "Plan" }));
    await fireEvent.click(screen.getByRole("button", { name: "Dispatch" }));
    expect(onplan).toHaveBeenCalledTimes(1);
    expect(onstart).toHaveBeenCalledTimes(1);
  });

  it("offers only Dispatch for a saved idea whose project has no ask lane", () => {
    render(BoardCard, {
      task: summary({ status: "BACKLOG", project: "wiki", title: "Improve search" }),
      parent: undefined,
      pullRequests: [],
      projectColor: "",
      showProject: false,
      now: Date.parse("2026-12-06T12:00:00Z"),
      sending: false,
      defaults: projectDefaults(OPTIONS),
      onplan: vi.fn(),
      onstart: vi.fn(),
      ondragstart: () => {},
      ondragend: () => {},
    });
    expect(screen.queryByRole("button", { name: "Plan" })).toBeNull();
    expect(screen.getByRole("button", { name: "Dispatch" })).toBeTruthy();
  });

  it("shows no action that only opens its own task, the title link doing it", () => {
    render(BoardCard, {
      task: summary({ status: "RUNNING", title: "Build it" }),
      parent: undefined,
      pullRequests: [],
      projectColor: "",
      showProject: false,
      now: Date.parse("2026-12-06T12:00:00Z"),
      sending: false,
      ondragstart: () => {},
      ondragend: () => {},
    });
    expect(screen.queryByRole("link", { name: "View run" })).toBeNull();
    expect(document.querySelector(".actions")).toBeNull();
  });

  it("opens the task drawer from its task controls button", async () => {
    const onopen = vi.fn();
    render(BoardCard, {
      task: summary({ title: "Improve search" }),
      parent: undefined,
      pullRequests: [],
      projectColor: "",
      showProject: false,
      now: Date.parse("2026-12-06T12:00:00Z"),
      sending: false,
      onopen,
      ondragstart: () => {},
      ondragend: () => {},
    });
    await fireEvent.click(screen.getByRole("button", { name: "Task controls for Improve search" }));
    expect(onopen).toHaveBeenCalledTimes(1);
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

describe("BoardCard pull request", () => {
  const props = {
    parent: undefined,
    projectColor: "",
    showProject: false,
    now: Date.parse("2026-12-06T12:00:00Z"),
    sending: false,
    ondragstart: () => {},
    ondragend: () => {},
  };

  it("links the pull request only through its chip, with no View PR action or empty actions row", () => {
    const pr = pullRequest("sperano/gordon", 7);
    const { container } = render(BoardCard, {
      ...props,
      task: summary({ status: "REVIEW" }),
      pullRequests: [pr],
    });
    const chip = screen.getByRole("link", { name: "sperano/gordon#7" });
    expect(chip.getAttribute("href")).toBe(pr.url);
    expect(screen.queryByRole("link", { name: "View PR" })).toBeNull();
    expect(container.querySelector(".actions")).toBeNull();
  });

  it("offers no Open task for a Review task with no pull request yet", () => {
    const { container } = render(BoardCard, { ...props, task: summary({ status: "REVIEW" }), pullRequests: [] });
    expect(screen.queryByRole("link", { name: "Open task" })).toBeNull();
    expect(container.querySelector(".actions")).toBeNull();
  });
});
