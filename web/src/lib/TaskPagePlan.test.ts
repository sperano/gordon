// The plan on the task page, end to end: the plan panel shows the task's
// latest plan and its picks, the stage stepper sends approvePlan/keepPlan
// with the real task id and a fresh key, and the page reads what became
// of a sent one back (commandOutcome's fallback, the same the other
// commands take) to stop following a run an approval never started.
import {
  act,
  cleanup,
  fireEvent,
  render,
  screen,
  within,
} from "@testing-library/svelte";
import { afterEach, describe, expect, it, vi } from "vitest";
import {
  UNKNOWN_OUTCOME_TEXT,
  type CommandsApi,
  type Outcome,
  type Receipt,
} from "./commands";
import { STORED_OUTCOME_POLL_LIMIT_MS } from "./outbox.svelte";
import { fakeApi } from "./newtask.fixture";
import type { NewTaskApi } from "./newtask";
import TaskPage from "./TaskPage.svelte";
import { FakeSource } from "./taskstream.fake";
import type { PlanRevision, PlanApproval } from "./plan";
import type { Thread } from "./thread";
import { entry, stream, thread } from "./thread.fixture";

const receipt = (command: string): Receipt => ({
  task: "1",
  command,
  duplicate: false,
});

const PLAN: PlanRevision = {
  revision: 1,
  title: "Add retry with backoff",
  brief: "Retry a failed call with exponential backoff.",
  outcome: "Transient failures recover without owner intervention.",
  scope: "The client library.",
  exclusions: [],
  acceptanceCriteria: ["A failed call is retried up to 3 times."],
  assumptions: [],
  openQuestions: [],
  shape: "TASK",
  task: { agent: null, effort: null, cores: null, memory: null },
  rationale: null,
  children: [],
  author: "session",
  createdAt: "2026-12-28T00:00:00Z",
  keptAt: null,
};

/** The plan tab's button that opens the run choices' selects. */
const EDIT = "✎ change before approving";

const READY_AT = "2026-12-28T00:00:00Z";

/** A task whose plan-now answered with PLAN: waiting on the owner, no run yet, so the stepper offers Approve and Keep for later. */
function withPlan(over: Partial<Thread> = {}): Thread {
  return thread({
    plan: PLAN,
    task: { ...thread().task, status: "WAITING_ON_YOU" },
    runs: [],
    planning: {
      state: "PLAN_READY",
      reason: null,
      requestedAt: READY_AT,
      updatedAt: READY_AT,
      baseRevision: 0,
    },
    ...over,
  });
}

/** The stored-outcome poll, short enough to step through with fake timers. */
const POLL_MS = 1_000;

function setup(t: Thread, tasks?: NewTaskApi, outcomePollMs?: number) {
  const sources: FakeSource[] = [];
  const commands: CommandsApi = {
    sendMessage: vi.fn(async () => receipt("do")),
    retract: vi.fn(async () => receipt("retract")),
    command: vi.fn(async (c) => receipt(c)),
    setAgent: vi.fn(async () => receipt("set-agent")),
    setResources: vi.fn(async () => receipt("set-resources")),
    setAccount: vi.fn(async () => receipt("set-account")),
    moveTask: vi.fn(async () => receipt("move")),
    setMode: vi.fn(async () => receipt("set-mode")),
    approvePlan: vi.fn(async () => receipt("approve-plan")),
    keepPlan: vi.fn(async () => receipt("keep-plan")),
    planNow: vi.fn(async () => receipt("plan-now")),
    cancelPlanning: vi.fn(),
    outcome: vi.fn(async () => ({ state: "waiting" as const })),
  };
  let n = 0;
  const { entries, truncated, ...side } = t;
  void entries;
  void truncated;
  const loadSide = vi.fn(async () => side);
  render(TaskPage, {
    id: "1",
    load: async () => t,
    loadSide,
    loadEvents: async () => ({ events: [], next: null }),
    openSource: (url: string) => {
      const s = new FakeSource(url);
      sources.push(s);
      return s;
    },
    defer: (render: () => void) => render(),
    commands,
    tasks,
    newKey: () => `k${++n}`,
    ...(outcomePollMs === undefined ? {} : { outcomePollMs }),
  });
  const emit = (type: string, value: unknown) =>
    act(() => sources[sources.length - 1].emit(type, value));
  return { commands, emit, loadSide };
}

/** Opens the Thread tab, where a plan tab was shown. */
async function openThread() {
  const tab = screen.queryByRole("tab", { name: "Thread" });
  if (tab) {
    await fireEvent.click(tab);
  }
}

async function settle() {
  await act(() => new Promise((r) => setTimeout(r, 0)));
}

/** settle, under fake timers. */
async function settleFake() {
  await act(() => vi.advanceTimersByTimeAsync(0));
}

describe("TaskPage plan", () => {
  afterEach(cleanup);

  it("opens the latest plan’s tab while it waits for the owner, the thread a tab away", async () => {
    setup(withPlan());
    await settle();
    const tabs = screen.getAllByRole("tab");
    expect(
      tabs.map((t) => [t.textContent, t.getAttribute("aria-selected")]),
    ).toEqual([
      ["Plan v1", "true"],
      ["Thread", "false"],
    ]);
    expect(screen.getByText("Add retry with backoff")).toBeTruthy();
    expect(
      screen.getByText("A failed call is retried up to 3 times."),
    ).toBeTruthy();
    expect(
      screen.getByText(
        "Transient failures recover without owner intervention.",
      ),
    ).toBeTruthy();
    expect(screen.getByText("The client library.")).toBeTruthy();
    expect(screen.queryByRole("list", { name: "Thread" })).toBeNull();
    await fireEvent.click(screen.getByRole("tab", { name: "Thread" }));
    expect(screen.getByRole("list", { name: "Thread" })).toBeTruthy();
    expect(screen.queryByText("Add retry with backoff")).toBeNull();
  });

  it("approves the plan with the task’s id and a fresh key", async () => {
    const { commands } = setup(withPlan());
    await settle();
    await fireEvent.click(
      screen.getByRole("button", { name: "Approve & run" }),
    );
    expect(commands.approvePlan).toHaveBeenCalledWith("1", "k1", 1, {
      agent: null,
      effort: null,
      cores: null,
      memory: null,
    });
  });

  it("keeps the agent picked in the plan panel and approves with it from the stepper", async () => {
    const { commands } = setup(withPlan(), fakeApi().api);
    await settle();
    await fireEvent.click(screen.getByRole("button", { name: EDIT }));
    const agent = screen.getByLabelText<HTMLSelectElement>("Agent");
    expect(agent.value).toBe("claude-opus");
    await fireEvent.change(agent, { target: { value: "gpt-sol" } });
    await settle();
    expect(screen.getByLabelText<HTMLSelectElement>("Agent").value).toBe(
      "gpt-sol",
    );
    await fireEvent.click(
      screen.getByRole("button", { name: "Approve & run" }),
    );
    expect(commands.approvePlan).toHaveBeenCalledWith("1", "k1", 1, {
      agent: "gpt-sol",
      effort: null,
      cores: null,
      memory: null,
    });
    expect(commands.setAgent).not.toHaveBeenCalled();
  });

  it("approves from the stage stepper with the picks made in the plan panel", async () => {
    const { commands } = setup(withPlan(), fakeApi().api);
    await settle();
    await fireEvent.click(screen.getByRole("button", { name: EDIT }));
    await fireEvent.change(screen.getByLabelText("Agent"), {
      target: { value: "gpt-sol" },
    });
    await fireEvent.change(screen.getByLabelText("Effort"), {
      target: { value: "xhigh" },
    });
    await settle();
    await fireEvent.click(
      screen.getByRole("button", { name: "Approve & run" }),
    );
    await settle();
    expect(commands.approvePlan).toHaveBeenCalledWith("1", "k1", 1, {
      agent: "gpt-sol",
      effort: "xhigh",
      cores: null,
      memory: null,
    });
  });

  it("drops the picks once a later revision replaces the one they were made on", async () => {
    const t = withPlan();
    const { commands, emit, loadSide } = setup(t, fakeApi().api);
    await settle();
    await fireEvent.click(screen.getByRole("button", { name: EDIT }));
    await fireEvent.change(screen.getByLabelText("Agent"), {
      target: { value: "gpt-sol" },
    });
    await settle();
    const { entries, truncated, ...side } = t;
    void entries;
    void truncated;
    loadSide.mockResolvedValueOnce({ ...side, plan: { ...PLAN, revision: 2 } });
    await emit("plan", {
      latest: 2,
      approved: 0,
      applied: false,
      planningState: "plan_ready",
      planningAt: null,
    });
    await settle();
    await fireEvent.click(screen.getByRole("button", { name: EDIT }));
    expect(screen.getByLabelText<HTMLSelectElement>("Agent").value).toBe(
      "claude-opus",
    );
    await fireEvent.click(
      screen.getByRole("button", { name: "Approve & run" }),
    );
    expect(commands.approvePlan).toHaveBeenCalledWith("1", "k1", 2, {
      agent: null,
      effort: null,
      cores: null,
      memory: null,
    });
  });

  it("keeps the plan for later with the task’s id and a fresh key", async () => {
    const { commands } = setup(withPlan());
    await settle();
    await fireEvent.click(
      screen.getByRole("button", { name: "Keep for later" }),
    );
    expect(commands.keepPlan).toHaveBeenCalledWith("1", "k1", 1);
  });

  it("shows nothing without a plan", async () => {
    setup(thread());
    await settle();
    expect(screen.queryByRole("button", { name: "Approve & run" })).toBeNull();
  });

  it("shows no action once the revision is already approved", async () => {
    const approval: PlanApproval = {
      revision: 1,
      approvedAt: "2026-12-28T00:00:00Z",
      resolved: [
        { agent: "claude-opus", effort: "high", cores: null, memory: null },
      ],
      applied: true,
      originalTitle: "Add retry",
      originalDescription: null,
      originalDescriptionFormat: null,
    };
    setup(withPlan({ planApproval: approval }));
    await settle();
    expect(screen.queryByRole("button", { name: "Approve & run" })).toBeNull();
  });

  it("offers the subtasks no start while the plan waits, and offers it again once the plan is approved", async () => {
    const agentSubtasks = {
      proposals: [
        {
          id: "5",
          title: "P1",
          mode: "DO" as const,
          state: "PROPOSED" as const,
          task: "21",
          blockedBy: [],
          outcome: null,
        },
      ],
      wake: null,
    };
    setup(withPlan({ agentSubtasks }));
    await settle();
    expect(screen.getByRole("button", { name: "Approve & run" })).toBeTruthy();
    expect(
      screen.getByRole("button", { name: "Approve subtask" }),
    ).toBeTruthy();
    expect(
      screen.queryByRole("button", { name: "Approve all and start" }),
    ).toBeNull();
    cleanup();
    const approval: PlanApproval = {
      revision: 1,
      approvedAt: "2026-12-28T00:00:00Z",
      resolved: [],
      applied: true,
      originalTitle: null,
      originalDescription: null,
      originalDescriptionFormat: null,
    };
    setup(withPlan({ agentSubtasks, planApproval: approval }));
    await settle();
    expect(
      screen.getByRole("button", { name: "Approve all and start" }),
    ).toBeTruthy();
  });

  it("shows the description above the plan section, which does not repeat it, and no Planning box once the plan is ready", async () => {
    setup(
      withPlan({
        description: "Let’s use **bold** text.",
        descriptionFormat: "MARKDOWN",
        planning: {
          state: "PLAN_READY",
          reason: null,
          requestedAt: "2026-12-28T00:00:00Z",
          updatedAt: "2026-12-28T00:00:00Z",
          baseRevision: 0,
        },
      }),
    );
    await settle();
    const description = screen.getByRole("region", { name: "Idea" });
    const plan = screen.getByRole("region", { name: "Plan" });
    expect(
      description.compareDocumentPosition(plan) &
        Node.DOCUMENT_POSITION_FOLLOWING,
    ).toBeTruthy();
    expect(within(description).getByText("bold").tagName).toBe("STRONG");
    expect(within(plan).queryByText("bold")).toBeNull();
    expect(screen.getAllByText("bold")).toHaveLength(1);
    expect(screen.queryByText("Original idea")).toBeNull();
    expect(screen.queryByRole("region", { name: "Planning" })).toBeNull();
  });

  it("shows no original idea once the plan is applied, only the task’s current description", async () => {
    const approval: PlanApproval = {
      revision: 1,
      approvedAt: "2026-12-28T00:00:00Z",
      resolved: [
        { agent: "claude-opus", effort: "high", cores: null, memory: null },
      ],
      applied: true,
      originalTitle: "Add retry",
      originalDescription: "<p>too much text</p>",
      originalDescriptionFormat: "HTML",
    };
    setup(
      withPlan({
        planApproval: approval,
        description: "The applied brief.",
        descriptionFormat: "MARKDOWN",
      }),
    );
    await settle();
    expect(screen.queryByText("too much text")).toBeNull();
    expect(screen.queryByText("Original idea")).toBeNull();
    expect(
      within(screen.getByRole("region", { name: "Idea" })).getByText(
        "The applied brief.",
      ),
    ).toBeTruthy();
  });

  it("loads the plan’s project options once, not again on every later refresh once the load fails", async () => {
    const { api } = fakeApi();
    api.options.mockRejectedValueOnce(new Error("boom"));
    const { emit, loadSide } = setup(withPlan(), api);
    await settle();
    expect(api.options).toHaveBeenCalledTimes(1);
    // Each new side-kind entry makes the page re-read its surroundings, replacing page.side
    // (and its plan) with a fresh object of the same content; none of these should retry options().
    await emit("entry", entry(10, { kind: "run_event" }));
    await settle();
    await emit("entry", entry(11, { kind: "run_event" }));
    await settle();
    expect(loadSide).toHaveBeenCalledTimes(2);
    expect(api.options).toHaveBeenCalledTimes(1);
  });

  it("shows a later revision the stream announces, the task’s status unchanged", async () => {
    const t = withPlan();
    const { emit, loadSide } = setup(t);
    await settle();
    const { entries, truncated, ...side } = t;
    void entries;
    void truncated;
    loadSide.mockResolvedValueOnce({
      ...side,
      plan: { ...PLAN, revision: 2, title: "Add retry with jitter" },
    });
    await emit("plan", {
      latest: 2,
      approved: 0,
      applied: false,
      planningState: "plan_ready",
      planningAt: null,
    });
    await settle();
    expect(loadSide).toHaveBeenCalledTimes(1);
    expect(screen.getByText("Add retry with jitter")).toBeTruthy();
    expect(screen.queryByText("Add retry with backoff")).toBeNull();
  });

  it("retries a failed options load once the task moves to another project", async () => {
    const { api } = fakeApi();
    api.options.mockRejectedValueOnce(new Error("boom"));
    const plan = withPlan();
    const { emit } = setup(plan, api);
    await settle();
    expect(api.options).toHaveBeenCalledTimes(1);
    await emit("task", { ...plan.task, project: "other" });
    await settle();
    expect(api.options).toHaveBeenCalledTimes(2);
  });
});

describe("TaskPage plan, approve and start", () => {
  afterEach(cleanup);

  const runItem = (uid: string) =>
    screen.getByRole("region", { name: `Run ${uid}` }).closest("li");

  /** Approves and starts from the stepper, lets the page poll the stored outcome for waitMs, runs check, then shows a new run, all under fake timers. */
  async function approveUnderFakeTimers(
    waitMs: number,
    emit: (type: string, value: unknown) => Promise<void>,
    check: () => void = () => {},
  ) {
    vi.useFakeTimers();
    try {
      await settleFake();
      await fireEvent.click(
        screen.getByRole("button", { name: "Approve & run" }),
      );
      await settleFake();
      await act(() => vi.advanceTimersByTimeAsync(waitMs));
      check();
      await emit("run", stream("bb", { runName: "run-b" }));
      await settleFake();
    } finally {
      vi.useRealTimers();
    }
  }

  async function scrolls(run: () => Promise<void>): Promise<Element[]> {
    const scroll = vi.spyOn(Element.prototype, "scrollIntoView");
    try {
      await run();
      for (const args of scroll.mock.calls) {
        expect(args).toEqual([{ block: "start" }]);
      }
      return scroll.mock.contexts as Element[];
    } finally {
      scroll.mockRestore();
    }
  }

  it("scrolls to the run the approval started, once, past the runs already shown", async () => {
    const scrolled = await scrolls(async () => {
      const { emit } = setup(withPlan());
      await settle();
      await emit("run", stream("aa", { runName: "run-a" }));
      await fireEvent.click(
        screen.getByRole("button", { name: "Approve & run" }),
      );
      await settle();
      await emit(
        "run",
        stream("bb", { runName: "run-b", createdAt: "2026-12-06T12:02:00Z" }),
      );
      await settle();
      await emit(
        "run",
        stream("cc", { runName: "run-c", createdAt: "2026-12-06T12:03:00Z" }),
      );
      await settle();
    });
    expect(scrolled).toEqual([runItem("run-b")]);
  });

  it("leaves the page where it is when a run starts without an approval", async () => {
    const scrolled = await scrolls(async () => {
      const { emit } = setup(withPlan());
      await settle();
      await emit("run", stream("bb", { runName: "run-b" }));
      await settle();
    });
    await openThread();
    expect(screen.getByRole("region", { name: "Run run-b" })).toBeTruthy();
    expect(scrolled).toEqual([]);
  });

  it("does not follow a run when approving a subtasks plan", async () => {
    const scrolled = await scrolls(async () => {
      const { emit } = setup(
        withPlan({ plan: { ...PLAN, shape: "CHILDREN" } }),
      );
      await settle();
      await fireEvent.click(
        screen.getByRole("button", { name: "Approve & queue subtasks" }),
      );
      await settle();
      await emit("run", stream("bb", { runName: "run-b" }));
      await settle();
    });
    await openThread();
    expect(screen.getByRole("region", { name: "Run run-b" })).toBeTruthy();
    expect(scrolled).toEqual([]);
  });

  it("does not follow a run when the approval could not be sent", async () => {
    const scrolled = await scrolls(async () => {
      const { commands, emit } = setup(withPlan());
      vi.mocked(commands.approvePlan).mockRejectedValueOnce(
        new Error("offline"),
      );
      await settle();
      await fireEvent.click(
        screen.getByRole("button", { name: "Approve & run" }),
      );
      await settle();
      expect(screen.getByRole("alert").textContent).toBe("not sent: offline");
      await emit("run", stream("bb", { runName: "run-b" }));
      await settle();
    });
    await openThread();
    expect(screen.getByRole("region", { name: "Run run-b" })).toBeTruthy();
    expect(scrolled).toEqual([]);
  });

  /** A do task in the backlog with no plan: the stepper offers Skip to Run. */
  const draft = () => thread({ task: { ...thread().task, status: "BACKLOG" } });

  /** Starts from the run settings panel (Skip to Run, then Start), then shows a new run. */
  async function startFromPanel(
    emit: (type: string, value: unknown) => Promise<void>,
  ) {
    await settle();
    await fireEvent.click(
      screen.getByRole("button", { name: "Skip to Run ▸" }),
    );
    await fireEvent.click(screen.getByRole("button", { name: "Start" }));
    await settle();
    await emit("run", stream("bb", { runName: "run-b" }));
    await settle();
  }

  it("follows the run a start from the run settings begins", async () => {
    const scrolled = await scrolls(async () => {
      const { emit } = setup(draft());
      await startFromPanel(emit);
    });
    expect(scrolled).toEqual([runItem("run-b")]);
  });

  it("does not follow a later run when the start from the run settings could not be sent", async () => {
    const scrolled = await scrolls(async () => {
      const { commands, emit } = setup(draft());
      vi.mocked(commands.command).mockRejectedValueOnce(new Error("offline"));
      await startFromPanel(emit);
      expect(commands.command).toHaveBeenCalledWith("startTask", "1", "k1");
    });
    await openThread();
    expect(screen.getByRole("region", { name: "Run run-b" })).toBeTruthy();
    expect(scrolled).toEqual([]);
  });

  it.each<[string, Outcome]>([
    ["refused", { state: "refused", unchanged: false, reason: "plan-changed" }],
    ["failed", { state: "failed", reason: "boom" }],
  ])("stops following once Gordon %s the approval", async (_name, o) => {
    const scrolled = await scrolls(async () => {
      const { commands, emit } = setup(withPlan(), undefined, POLL_MS);
      vi.mocked(commands.outcome).mockResolvedValue(o);
      await approveUnderFakeTimers(POLL_MS, emit);
    });
    await openThread();
    expect(screen.getByRole("region", { name: "Run run-b" })).toBeTruthy();
    expect(scrolled).toEqual([]);
  });

  it("stops following once Gordon never says what became of the approval", async () => {
    const scrolled = await scrolls(async () => {
      const { emit } = setup(withPlan(), undefined, POLL_MS);
      await approveUnderFakeTimers(STORED_OUTCOME_POLL_LIMIT_MS, emit, () => {
        expect(screen.getByText(UNKNOWN_OUTCOME_TEXT)).toBeTruthy();
      });
    });
    await openThread();
    expect(screen.getByRole("region", { name: "Run run-b" })).toBeTruthy();
    expect(scrolled).toEqual([]);
  });

  it("follows a start from the run settings made after Gordon refused the approval", async () => {
    const scrolled = await scrolls(async () => {
      const { commands, emit } = setup(withPlan(), undefined, POLL_MS);
      vi.mocked(commands.outcome).mockResolvedValue({
        state: "refused",
        unchanged: false,
        reason: "plan-changed",
      });
      vi.useFakeTimers();
      try {
        await settleFake();
        await fireEvent.click(
          screen.getByRole("button", { name: "Approve & run" }),
        );
        await act(() => vi.advanceTimersByTimeAsync(POLL_MS));
        await fireEvent.click(screen.getByRole("button", { name: "More ▾" }));
        await fireEvent.click(
          screen.getByRole("menuitem", { name: "Run without the plan" }),
        );
        await fireEvent.click(screen.getByRole("button", { name: "Start" }));
        await act(() => vi.advanceTimersByTimeAsync(POLL_MS));
        expect(commands.command).toHaveBeenCalledWith("startTask", "1", "k2");
        await emit("run", stream("bb", { runName: "run-b" }));
        await settleFake();
      } finally {
        vi.useRealTimers();
      }
    });
    expect(scrolled).toEqual([runItem("run-b")]);
  });

  it("keeps following a start from the run settings made while the approval was on its way, once the approval could not be sent", async () => {
    const scrolled = await scrolls(async () => {
      const { commands, emit } = setup(withPlan());
      let reject: (e: Error) => void = () => {};
      vi.mocked(commands.approvePlan).mockImplementationOnce(
        () => new Promise((_, r) => (reject = r)),
      );
      await settle();
      await fireEvent.click(
        screen.getByRole("button", { name: "Approve & run" }),
      );
      await fireEvent.click(screen.getByRole("button", { name: "More ▾" }));
      await fireEvent.click(
        screen.getByRole("menuitem", { name: "Run without the plan" }),
      );
      await fireEvent.click(screen.getByRole("button", { name: "Start" }));
      await settle();
      expect(commands.command).toHaveBeenCalledWith("startTask", "1", "k2");
      await act(() => reject(new Error("offline")));
      await settle();
      await emit("run", stream("bb", { runName: "run-b" }));
      await settle();
    });
    expect(scrolled).toEqual([runItem("run-b")]);
  });

  it("keeps following once Gordon recorded the approval", async () => {
    const scrolled = await scrolls(async () => {
      const { commands, emit } = setup(withPlan(), undefined, POLL_MS);
      vi.mocked(commands.outcome).mockResolvedValue({ state: "recorded" });
      await approveUnderFakeTimers(POLL_MS, emit);
    });
    expect(scrolled).toEqual([runItem("run-b")]);
  });
});
