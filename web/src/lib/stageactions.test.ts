import { describe, expect, it } from "vitest";
import {
  AUTO_MERGE_ON,
  PLAN_NOW_COMMAND,
  ROW_COMMANDS,
  type RowCommand,
  type RowCommandSpec,
} from "./commands";
import {
  actionSlot,
  busyActions,
  COMPARE_REASONS,
  PLAN_REASONS,
  planChangedReason,
  REVISE_SENT_REASON,
  stageActions,
  TASK_MENU_COMMANDS,
  type ActionFacts,
  type StageAction,
  type StageActions,
} from "./stageactions";

function spec(command: RowCommand): RowCommandSpec {
  if (command === "planNow") {
    return PLAN_NOW_COMMAND;
  }
  const found = ROW_COMMANDS.find((c) => c.command === command);
  if (!found) {
    throw new Error(command);
  }
  return found;
}

function specs(...commands: RowCommand[]): RowCommandSpec[] {
  return commands.map(spec);
}

const CLOSES: RowCommand[] = ["completeTask", "closeTask", "deleteTask"];
const PLAN_TASK = { revision: 2, shape: "TASK" as const, keptAt: null };
const PLAN_CHILDREN = { revision: 1, shape: "CHILDREN" as const, keptAt: null };
const PRS = [
  {
    repository: "sperano/gordon",
    number: 7,
    url: "https://github.com/sperano/gordon/pull/7",
  },
  {
    repository: "sperano/wiki",
    number: 3,
    url: "https://github.com/sperano/wiki/pull/3",
  },
];

function facts(
  over: Partial<ActionFacts> = {},
  task: Partial<ActionFacts["task"]> = {},
): ActionFacts {
  return {
    stage: "DRAFT",
    task: {
      status: "BACKLOG",
      mode: "DO",
      archived: false,
      deleted: false,
      awaitingApproval: false,
      ...task,
    },
    planning: null,
    plan: null,
    approval: null,
    commands: [],
    askLane: true,
    pullRequests: [],
    live: false,
    ...over,
  };
}

/** Each action as [kind, label, disabled reason or ''], main and more. */
function view(a: StageActions) {
  const row = (x: StageAction) => [x.kind, x.label, x.disabled ?? ""];
  return { main: a.main.map(row), more: a.more.map(row) };
}

describe("stageActions at Draft", () => {
  it("offers Plan first and Skip to Run, leaving the closes to the Task menu and auto merge to the run settings", () => {
    const a = stageActions(
      facts({
        commands: specs("planNow", "startTask", "mergeWhenGreen", ...CLOSES),
      }),
    );
    expect(view(a)).toEqual({
      main: [
        ["plan", "Plan this task", ""],
        ["skipToRun", "Skip to Run ▸", ""],
      ],
      more: [],
    });
    expect(a.main[0].primary).toBe(true);
    expect(a.main[1].primary).toBeUndefined();
  });

  it("offers Start when unblocked instead of Skip to Run while an open task blocks the task", () => {
    const a = stageActions(
      facts({ commands: specs("planNow", "startTask"), openBlockers: 1 }),
    );
    expect(view(a).main).toEqual([
      ["plan", "Plan this task", ""],
      ["skipToRun", "Start when unblocked ▸", ""],
    ]);
    expect(a.main[1].hint).toBe(
      "Queue the task: its agent starts by itself once every task blocking it is done: check its run settings first",
    );
  });

  it("offers no Skip to Run when no start applies", () => {
    expect(
      view(stageActions(facts({ commands: specs("planNow") }))).main,
    ).toEqual([["plan", "Plan this task", ""]]);
  });

  it.each([
    ["an ops task", {}, { mode: "OPS" as const }, PLAN_REASONS.ops],
    ["a chat task", {}, { mode: "ASK" as const }, PLAN_REASONS.notDo],
    [
      "a project without an ask lane",
      { askLane: false },
      {},
      PLAN_REASONS.noAskLane,
    ],
    [
      "a project whose lanes are not read",
      { askLane: undefined },
      {},
      PLAN_REASONS.reading,
    ],
    [
      "an agent's subtask awaiting the go",
      {},
      { awaitingApproval: true },
      PLAN_REASONS.awaitingGo,
    ],
    ["a plan or start already sent", { sent: true }, {}, PLAN_REASONS.sent],
    [
      "a task whose plan is approved",
      { approval: { revision: 1 } },
      {},
      PLAN_REASONS.approved,
    ],
    [
      "a task out of the backlog",
      {},
      { status: "WAITING_ON_YOU" as const },
      PLAN_REASONS.notBacklog,
    ],
    ["a backlog task Gordon would refuse it for", {}, {}, PLAN_REASONS.refused],
  ])("disables Plan for %s, saying why", (_, over, task, reason) => {
    const a = stageActions(
      facts({ commands: specs("startTask"), ...over }, task),
    );
    expect(view(a).main).toEqual([
      ["plan", "Plan this task", reason],
      ["skipToRun", "Skip to Run ▸", ""],
    ]);
  });

  it("names the ops reason before the lane reason", () => {
    expect(
      stageActions(facts({ askLane: false }, { mode: "OPS" })).main[0].disabled,
    ).toBe(PLAN_REASONS.ops);
  });

  it("puts the commands it does not place in More", () => {
    expect(
      view(stageActions(facts({ commands: specs("restartTask", "rereview") })))
        .more,
    ).toEqual([
      ["command", "Restart", ""],
      ["command", "Re-review", ""],
    ]);
  });
});

const ANSWERED = { state: "PLAN_READY" as const };

describe("stageActions at Plan", () => {
  it("approves a proposed one-task plan or keeps it for later, the rest in More", () => {
    const a = stageActions(
      facts(
        {
          stage: "PLAN",
          planning: ANSWERED,
          plan: PLAN_TASK,
          commands: specs("startTask", "mergeWhenGreen", ...CLOSES),
        },
        { status: "WAITING_ON_YOU" },
      ),
    );
    expect(view(a)).toEqual({
      main: [
        ["approve", "Approve & run", ""],
        ["keepPlan", "Keep for later", ""],
      ],
      more: [
        ["compare", "Compare v1 ↔ v2", ""],
        ["runWithoutPlan", "Run without the plan", ""],
        ["discardPlan", "Discard plan", ""],
      ],
    });
    expect(a.main[0].primary).toBe(true);
    expect(a.main[1].primary).toBeUndefined();
    expect(a.more[2].danger).toBe(true);
    expect(a.main[0].hint).toBe("Approve revision 2 of the plan");
    expect(a.main[1].hint).toBe(
      "Keep revision 2 undecided: the task goes back to the backlog",
    );
  });

  it("names a children plan approval, and a first revision has nothing to compare", () => {
    const a = stageActions(
      facts(
        { stage: "PLAN", planning: ANSWERED, plan: PLAN_CHILDREN },
        { status: "WAITING_ON_YOU" },
      ),
    );
    expect(view(a)).toEqual({
      main: [
        ["approve", "Approve & queue subtasks", ""],
        ["keepPlan", "Keep for later", ""],
      ],
      more: [
        ["compare", "Compare revisions", COMPARE_REASONS.single],
        ["discardPlan", "Discard plan", ""],
      ],
    });
  });

  it("offers no Keep for a plan kept already", () => {
    const kept = { ...PLAN_TASK, keptAt: "2027-01-02T09:00:00Z" };
    const a = stageActions(
      facts(
        { stage: "PLAN", planning: ANSWERED, plan: kept },
        { status: "WAITING_ON_YOU" },
      ),
    );
    expect(view(a).main.map((r) => r[0])).toEqual(["approve"]);
    expect(view(a).more.map((r) => r[0])).toEqual(["compare", "discardPlan"]);
  });

  it("offers neither Keep nor Discard for a kept plan back in the backlog", () => {
    const kept = { ...PLAN_TASK, keptAt: "2027-01-02T09:00:00Z" };
    const a = stageActions(
      facts({
        stage: "PLAN",
        planning: { state: "SUPERSEDED" },
        plan: kept,
        commands: specs("startTask"),
      }),
    );
    expect(view(a)).toEqual({
      main: [["approve", "Approve & run", ""]],
      more: [
        ["compare", "Compare v1 ↔ v2", ""],
        ["runWithoutPlan", "Run without the plan", ""],
      ],
    });
  });

  it("acts on an older revision shown: Approve and Keep say the plan changed, Compare pairs it with the one before", () => {
    const three = { ...PLAN_TASK, revision: 3 };
    const a = stageActions(
      facts(
        { stage: "PLAN", planning: ANSWERED, plan: three, shown: 2 },
        { status: "WAITING_ON_YOU" },
      ),
    );
    const changed =
      "Plan changed: v3 replaced this revision. Open the Plan v3 tab to decide it.";
    expect(planChangedReason(3)).toBe(changed);
    expect(view(a)).toEqual({
      main: [
        ["approve", "Approve & run", changed],
        ["keepPlan", "Keep for later", changed],
      ],
      more: [
        ["compare", "Compare v1 ↔ v2", ""],
        ["discardPlan", "Discard plan", ""],
      ],
    });
    expect(a.main[0].hint).toBe("Approve revision 2 of the plan");
  });

  it("holds Approve and Keep while a Revise sent is not yet reflected, the rest in More still offered", () => {
    const a = stageActions(
      facts(
        { stage: "PLAN", planning: ANSWERED, plan: PLAN_TASK, revising: true },
        { status: "WAITING_ON_YOU" },
      ),
    );
    expect(REVISE_SENT_REASON).toBe(
      "Changes requested: wait for the revised plan.",
    );
    expect(view(a)).toEqual({
      main: [
        ["approve", "Approve & run", REVISE_SENT_REASON],
        ["keepPlan", "Keep for later", REVISE_SENT_REASON],
      ],
      more: [
        ["compare", "Compare v1 ↔ v2", ""],
        ["discardPlan", "Discard plan", ""],
      ],
    });
  });

  it("names the older revision before a Revise sent", () => {
    const three = { ...PLAN_TASK, revision: 3 };
    const a = stageActions(
      facts(
        {
          stage: "PLAN",
          planning: ANSWERED,
          plan: three,
          shown: 2,
          revising: true,
        },
        { status: "WAITING_ON_YOU" },
      ),
    );
    expect(view(a).main.map((r) => r[2])).toEqual([
      planChangedReason(3),
      planChangedReason(3),
    ]);
  });

  it("acts on the latest revision when it is the one shown", () => {
    const a = stageActions(
      facts(
        { stage: "PLAN", planning: ANSWERED, plan: PLAN_TASK, shown: 2 },
        { status: "WAITING_ON_YOU" },
      ),
    );
    expect(view(a).main).toEqual([
      ["approve", "Approve & run", ""],
      ["keepPlan", "Keep for later", ""],
    ]);
    expect(a.more.find((x) => x.kind === "compare")?.hint).toBe(
      "Compare revision 2 of the plan with the one before it",
    );
  });

  it("has nothing to compare for a first revision shown under a later one, and says a later one has", () => {
    const a = stageActions(
      facts(
        { stage: "PLAN", planning: ANSWERED, plan: PLAN_TASK, shown: 1 },
        { status: "WAITING_ON_YOU" },
      ),
    );
    expect(view(a).more.find((r) => r[0] === "compare")).toEqual([
      "compare",
      "Compare revisions",
      COMPARE_REASONS.first,
    ]);
    expect(COMPARE_REASONS.first).toBe(
      "The first revision has nothing before it: compare a later one from its tab.",
    );
  });

  it("offers only Skip to Run while a request revises the plan", () => {
    const a = stageActions(
      facts({
        stage: "PLAN",
        planning: { state: "PLANNING" },
        plan: PLAN_TASK,
        commands: specs("startTask"),
      }),
    );
    expect(view(a)).toEqual({
      main: [["skipToRun", "Skip to Run ▸", ""]],
      more: [],
    });
  });

  it("offers Start when unblocked while a request revises the plan of a blocked task", () => {
    const a = stageActions(
      facts({
        stage: "PLAN",
        planning: { state: "PLANNING" },
        plan: PLAN_TASK,
        commands: specs("startTask"),
        openBlockers: 1,
      }),
    );
    expect(view(a)).toEqual({
      main: [["skipToRun", "Start when unblocked ▸", ""]],
      more: [],
    });
  });

  it("offers no approval of a revision approved already", () => {
    const a = stageActions(
      facts(
        {
          stage: "PLAN",
          planning: ANSWERED,
          plan: PLAN_TASK,
          approval: { revision: 2 },
        },
        { status: "WAITING_ON_YOU" },
      ),
    );
    expect(view(a)).toEqual({
      main: [],
      more: [["discardPlan", "Discard plan", ""]],
    });
  });

  it("offers Skip to Run and Discard on a question", () => {
    const a = stageActions(
      facts(
        {
          stage: "PLAN",
          planning: { state: "NEEDS_YOUR_ANSWER" },
          commands: specs("startTask"),
        },
        { status: "WAITING_ON_YOU" },
      ),
    );
    expect(view(a)).toEqual({
      main: [["skipToRun", "Skip to Run ▸", ""]],
      more: [["discardPlan", "Discard plan", ""]],
    });
  });

  it("offers nothing while planning without a start", () => {
    expect(
      view(
        stageActions(
          facts({ stage: "PLAN", planning: { state: "WAITING_FOR_SESSION" } }),
        ),
      ),
    ).toEqual({ main: [], more: [] });
  });

  it("drops the auto-merge toggle off too before the run", () => {
    const a = stageActions(
      facts({
        stage: "PLAN",
        planning: { state: "FAILED" },
        commands: [{ ...spec("mergeWhenGreen"), ...AUTO_MERGE_ON, on: true }],
      }),
    );
    expect(a.more).toEqual([]);
  });
});

describe("stageActions at Run", () => {
  it("offers the live log and Stop run, with the cancel command, and auto merge in More", () => {
    const a = stageActions(
      facts(
        {
          stage: "RUN",
          live: true,
          commands: specs("cancelTask", "mergeWhenGreen", ...CLOSES),
        },
        { status: "RUNNING" },
      ),
    );
    expect(view(a)).toEqual({
      main: [
        ["liveLog", "Live log", ""],
        ["stopRun", "Stop run", ""],
      ],
      more: [["command", "Auto merge", ""]],
    });
    expect(a.main[1].danger).toBe(true);
    expect(a.main[1].command).toBe(spec("cancelTask"));
    expect(a.main[1].hint).toBe(spec("cancelTask").hint);
  });

  it("names the cancel of a running task Stop run even before its run is listed, with no live log", () => {
    const a = stageActions(
      facts(
        { stage: "RUN", commands: specs("cancelTask") },
        { status: "RUNNING" },
      ),
    );
    expect(view(a).main).toEqual([["stopRun", "Stop run", ""]]);
  });

  it("names the cancel of a queued start Cancel start, with no second start", () => {
    const a = stageActions(
      facts(
        { stage: "RUN", commands: specs("cancelTask", "startTask") },
        { status: "QUEUED" },
      ),
    );
    expect(view(a).main).toEqual([["stopRun", "Cancel start", ""]]);
  });

  it("offers a failed run its restart in More", () => {
    expect(
      view(
        stageActions(
          facts(
            { stage: "RUN", commands: specs("restartTask") },
            { status: "WAITING_ON_YOU" },
          ),
        ),
      ),
    ).toEqual({
      main: [],
      more: [["command", "Restart", ""]],
    });
  });

  it("offers Run again, opening the run settings, to a task back in the backlog after a run", () => {
    const a = stageActions(
      facts(
        { stage: "RUN", commands: specs("startTask", "restartTask") },
        { status: "BACKLOG" },
      ),
    );
    expect(view(a)).toEqual({
      main: [["skipToRun", "Run again ▸", ""]],
      more: [["command", "Restart", ""]],
    });
  });

  it("offers Start when unblocked instead of Run again while an open task blocks the task", () => {
    const a = stageActions(
      facts(
        { stage: "RUN", commands: specs("startTask"), openBlockers: 2 },
        { status: "BACKLOG" },
      ),
    );
    expect(view(a).main).toEqual([["skipToRun", "Start when unblocked ▸", ""]]);
  });
});

describe("stageActions at Review, Done and Won't do", () => {
  it("links each pull request, the review commands in More", () => {
    const a = stageActions(
      facts(
        {
          stage: "REVIEW",
          pullRequests: PRS,
          commands: specs("rereview", "mergePullRequest", ...CLOSES),
        },
        { status: "READY_TO_MERGE" },
      ),
    );
    expect(a.main.map((x) => [x.kind, x.label, x.href])).toEqual([
      [
        "pullRequest",
        "sperano/gordon#7",
        "https://github.com/sperano/gordon/pull/7",
      ],
      [
        "pullRequest",
        "sperano/wiki#3",
        "https://github.com/sperano/wiki/pull/3",
      ],
    ]);
    expect(view(a).more).toEqual([
      ["command", "Re-review", ""],
      ["command", "Merge", ""],
    ]);
  });

  it("offers Run again after the links when the task can be started again", () => {
    const a = stageActions(
      facts(
        {
          stage: "REVIEW",
          pullRequests: PRS.slice(0, 1),
          commands: specs("startTask"),
        },
        { status: "BACKLOG" },
      ),
    );
    expect(view(a)).toEqual({
      main: [
        ["pullRequest", "sperano/gordon#7", ""],
        ["skipToRun", "Run again ▸", ""],
      ],
      more: [],
    });
  });

  it("offers Stop run after the links while a run of the task is live, with the cancel command, and no Run again", () => {
    const a = stageActions(
      facts(
        { stage: "REVIEW", pullRequests: PRS.slice(0, 1), commands: specs("cancelTask", "startTask", "rereview") },
        { status: "REVIEW" },
      ),
    );
    expect(view(a)).toEqual({
      main: [
        ["pullRequest", "sperano/gordon#7", ""],
        ["stopRun", "Stop run", ""],
      ],
      more: [["command", "Re-review", ""]],
    });
    expect(a.main[1].danger).toBe(true);
    expect(a.main[1].command).toBe(spec("cancelTask"));
    expect(a.main[1].hint).toBe(spec("cancelTask").hint);
  });

  it("offers Start when unblocked after the links while an open task blocks the task", () => {
    const a = stageActions(
      facts(
        {
          stage: "REVIEW",
          pullRequests: PRS.slice(0, 1),
          commands: specs("startTask"),
          openBlockers: 1,
        },
        { status: "BACKLOG" },
      ),
    );
    expect(view(a).main).toEqual([
      ["pullRequest", "sperano/gordon#7", ""],
      ["skipToRun", "Start when unblocked ▸", ""],
    ]);
  });

  it.each(["DONE", "WONT_DO"] as const)("offers nothing at %s", (stage) => {
    expect(
      stageActions(
        facts({ stage, commands: specs("deleteTask") }, { status: stage }),
      ),
    ).toEqual({ main: [], more: [] });
  });

  it.each([{ archived: true }, { deleted: true }])(
    "offers an archived or deleted task only its links (%o)",
    (task) => {
      const review = stageActions(
        facts(
          {
            stage: "REVIEW",
            pullRequests: PRS.slice(0, 1),
            commands: specs("rereview", "startTask"),
          },
          task,
        ),
      );
      expect(view(review)).toEqual({
        main: [["pullRequest", "sperano/gordon#7", ""]],
        more: [],
      });
      expect(
        stageActions(facts({ commands: specs("planNow", "startTask") }, task)),
      ).toEqual({ main: [], more: [] });
    },
  );
});

describe("actionSlot and busyActions", () => {
  const cancel = spec("cancelTask");
  it.each([
    [{ kind: "plan" }, "planNow"],
    [{ kind: "approve" }, "approvePlan"],
    [{ kind: "keepPlan" }, "keepPlan"],
    [{ kind: "discardPlan" }, "cancelPlanning"],
    [{ kind: "stopRun", command: cancel }, "cancelTask"],
    [{ kind: "command", command: spec("rereview") }, "rereview"],
    [{ kind: "command" }, undefined],
    [{ kind: "skipToRun" }, undefined],
    [{ kind: "runWithoutPlan" }, undefined],
    [{ kind: "liveLog" }, undefined],
    [{ kind: "pullRequest" }, undefined],
    [{ kind: "compare" }, undefined],
  ] as [Pick<StageAction, "kind" | "command">, string | undefined][])(
    "sends %o under %s",
    (a, slot) => {
      expect(actionSlot({ label: "x", hint: "", ...a })).toBe(slot);
    },
  );

  it("names the actions whose slot is busy, main and More", () => {
    const a = stageActions(
      facts(
        {
          stage: "PLAN",
          planning: ANSWERED,
          plan: PLAN_TASK,
          commands: specs("startTask", "rereview"),
        },
        { status: "WAITING_ON_YOU" },
      ),
    );
    expect([
      ...busyActions(
        a,
        new Set(["approvePlan", "cancelPlanning", "rereview", "startTask"]),
      ),
    ]).toEqual(["Approve & run", "Discard plan", "Re-review"]);
  });

  it("lists the Task menu commands", () => {
    expect(TASK_MENU_COMMANDS).toEqual([
      "completeTask",
      "closeTask",
      "deleteTask",
    ]);
  });
});
