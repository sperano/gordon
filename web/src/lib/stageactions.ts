// The next-step actions at the right of the task page's stage stepper:
// what moves the task on from the stage it is at (stage.ts). Each calls
// a mutation the page already sends (the row commands of commands.ts,
// approvePlan, keepPlan, cancelPlanning); the rest of the row's commands
// that apply (restart, re-review, merge, auto merge) go in the stage's
// More menu, and the closes, the delete and the move in the Task menu
// (TaskMenu.svelte), so no command the page offered before is lost.
import { START_WHEN_UNBLOCKED, START_WHEN_UNBLOCKED_HINT } from "./boardaction";
import {
  PLAN_NOW_SLOT,
  START_SLOT,
  type RowCommand,
  type RowCommandSpec,
} from "./commands";
import type { PlanApproval, PlanRevision } from "./plan";
import { planAwaitsDecision } from "./plan";
import { planningCancellable, type PlanningActivity } from "./planning";
import type { Stage } from "./stage";
import type { PullRequest, TaskSummary } from "./thread";

export type StageActionKind =
  | "plan"
  | "skipToRun"
  | "approve"
  | "keepPlan"
  | "compare"
  | "runWithoutPlan"
  | "discardPlan"
  | "liveLog"
  | "stopRun"
  | "pullRequest"
  | "command";

export interface StageAction {
  kind: StageActionKind;
  label: string;
  /** What the button's title says it does. */
  hint: string;
  primary?: boolean;
  danger?: boolean;
  /** Why it cannot be used now; the button shows disabled with it as its title. */
  disabled?: string;
  /** A link's address (a pull request). */
  href?: string;
  /** The row command it sends (Stop run, and every kind 'command'). */
  command?: RowCommandSpec;
}

/** The stepper's actions: its buttons, and its More menu's items. */
export interface StageActions {
  main: StageAction[];
  more: StageAction[];
}

/** What the actions read of the task, beside its stage. */
export interface ActionFacts {
  stage: Stage;
  task: Pick<
    TaskSummary,
    "status" | "mode" | "archived" | "deleted" | "awaitingApproval"
  >;
  planning: Pick<PlanningActivity, "state"> | null | undefined;
  plan: Pick<PlanRevision, "revision" | "shape" | "keptAt"> | null;
  approval: Pick<PlanApproval, "revision"> | null;
  /** The plan revision the page shows (plantabs.ts shownRevision), which Approve, Keep and Compare act on; undefined: the latest (plan's). */
  shown?: number;
  /** The page's row commands (commands.ts pageCommands): what Gordon would accept now. */
  commands: RowCommandSpec[];
  /** Whether the project has an ask lane; undefined while its options are not read. */
  askLane: boolean | undefined;
  pullRequests: PullRequest[];
  /** Whether a run of the task's own work is live (stage.ts liveTaskRun). */
  live: boolean;
  /** Whether a start or a Plan sent from the page is recorded (commands.ts startRecorded, planNowRecorded). */
  sent?: boolean;
  /** Whether a Revise sent from the page is neither refused nor failed and its planning request not yet shown: Approve and Keep wait for the revision. */
  revising?: boolean;
  /** How many open tasks block it (TaskSummary.openBlockers): a start then queues it until they are done. */
  openBlockers?: number;
}

/** Why Plan is disabled. */
export const PLAN_REASONS = {
  ops: "Plan is for code changes: an ops task runs without one.",
  notDo: "Plan is for code changes (do tasks) only.",
  noAskLane: "This project has no ask lane: no Session drafts its plans.",
  reading: "Reading the project's lanes…",
  awaitingGo: "An agent's subtask: give it your go before planning it.",
  approved: "Its plan is approved already.",
  notBacklog: "Only a task in the backlog is planned.",
  sent: "A plan or a start was sent: waiting for Gordon.",
  refused: "Gordon would refuse a plan for this task now.",
} as const;

/** Why Compare revisions is disabled. */
export const COMPARE_REASONS = {
  single: "Only one revision so far.",
  first:
    "The first revision has nothing before it: compare a later one from its tab.",
} as const;

/** Why Approve or Keep is disabled on an older revision shown: a later one replaced it, and Gordon would refuse it (plan-changed). */
export function planChangedReason(latest: number): string {
  return `Plan changed: v${latest} replaced this revision. Open the Plan v${latest} tab to decide it.`;
}

/** Why Approve and Keep are disabled while a Revise sent is not yet reflected: the revision it asks for replaces the one shown. */
export const REVISE_SENT_REASON =
  "Changes requested: wait for the revised plan.";

/** The row commands the stepper's own buttons or the Task menu send; the others that apply go in the stage's More menu. */
const PLACED: RowCommand[] = [
  START_SLOT,
  PLAN_NOW_SLOT,
  "cancelTask",
  "completeTask",
  "closeTask",
  "deleteTask",
];

/** The row commands the Task menu sends. */
export const TASK_MENU_COMMANDS: RowCommand[] = [
  "completeTask",
  "closeTask",
  "deleteTask",
];

function has(
  commands: RowCommandSpec[],
  command: RowCommand,
): RowCommandSpec | undefined {
  return commands.find((c) => c.command === command);
}

/** Plan at the Draft stage: offered when the row holds it, else disabled with the first reason that applies. */
function planAction(f: ActionFacts): StageAction {
  const action: StageAction = {
    kind: "plan",
    label: "Plan this task",
    hint: "Ask the project's Session for a plan you approve, starting nothing",
    primary: true,
  };
  if (has(f.commands, PLAN_NOW_SLOT)) {
    return action;
  }
  return { ...action, disabled: planReason(f) };
}

function planReason(f: ActionFacts): string {
  if (f.task.mode === "OPS") {
    return PLAN_REASONS.ops;
  }
  if (f.task.mode !== "DO") {
    return PLAN_REASONS.notDo;
  }
  if (f.askLane === false) {
    return PLAN_REASONS.noAskLane;
  }
  if (f.askLane === undefined) {
    return PLAN_REASONS.reading;
  }
  if (f.task.awaitingApproval) {
    return PLAN_REASONS.awaitingGo;
  }
  if (f.sent) {
    return PLAN_REASONS.sent;
  }
  if (f.approval !== null) {
    return PLAN_REASONS.approved;
  }
  return f.task.status === "BACKLOG"
    ? PLAN_REASONS.refused
    : PLAN_REASONS.notBacklog;
}

const SKIP_TO_RUN: StageAction = {
  kind: "skipToRun",
  label: "Skip to Run ▸",
  hint: "Start the task's agent now, without a plan: check its run settings first",
};

const RUN_WITHOUT_PLAN: StageAction = {
  kind: "runWithoutPlan",
  label: "Run without the plan",
  hint: "Start the task's agent on its description, setting the plan aside",
};

/** Start at the Run or Review stage (a task back in the backlog after a run): it opens the run settings, as Skip to Run does. */
const RUN_AGAIN: StageAction = {
  kind: "skipToRun",
  label: "Run again ▸",
  hint: "Start the task's agent again: check its run settings first",
};

/** A start (Skip to Run, Run again) of a task an open task blocks: it queues the task, which starts by itself once they are done. */
const START_UNBLOCKED: StageAction = {
  kind: "skipToRun",
  label: `${START_WHEN_UNBLOCKED} ▸`,
  hint: `${START_WHEN_UNBLOCKED_HINT}: check its run settings first`,
};

/** start (SKIP_TO_RUN or RUN_AGAIN) as the task's blockers make it: Start when unblocked while an open task blocks it. */
function startAction(f: ActionFacts, start: StageAction): StageAction {
  return (f.openBlockers ?? 0) > 0 ? START_UNBLOCKED : start;
}

const DISCARD_PLAN: StageAction = {
  kind: "discardPlan",
  label: "Discard plan",
  hint: "Set the plan aside: the task goes back to the backlog as a draft",
  danger: true,
};

/** Whether the planning request's answer holds the task waiting on the owner: Discard (cancelPlanning) supersedes it, Keep for later too. */
function answered(f: ActionFacts): boolean {
  return (
    f.task.status === "WAITING_ON_YOU" &&
    (f.planning?.state === "PLAN_READY" ||
      f.planning?.state === "NEEDS_YOUR_ANSWER")
  );
}

/** Whether the owner can decide the plan shown: it awaits a decision and no request open on it is revising it. */
function decidable(f: ActionFacts): boolean {
  return (
    planAwaitsDecision(f.plan, f.approval) &&
    !(f.planning && planningCancellable(f.planning.state))
  );
}

/** Why Compare is disabled for the revision shown, when the latest is latest; undefined when it has one before it. */
function compareReason(shown: number, latest: number): string | undefined {
  if (shown > 1) {
    return undefined;
  }
  return latest > 1 ? COMPARE_REASONS.first : COMPARE_REASONS.single;
}

/** The Compare item for the revision shown: it with the one before it. */
function compareAction(shown: number, latest: number): StageAction {
  return {
    kind: "compare",
    label:
      shown > 1 ? `Compare v${shown - 1} ↔ v${shown}` : "Compare revisions",
    hint: `Compare revision ${shown} of the plan with the one before it`,
    disabled: compareReason(shown, latest),
  };
}

function planStage(f: ActionFacts): StageActions {
  const start = !!has(f.commands, START_SLOT);
  if (!f.plan || !decidable(f)) {
    return {
      main: start ? [startAction(f, SKIP_TO_RUN)] : [],
      more: answered(f) ? [DISCARD_PLAN] : [],
    };
  }
  const plan = f.plan;
  const shown = f.shown ?? plan.revision;
  // Approve and Keep share why they wait: an older revision shown, else a Revise not yet reflected.
  const held =
    shown !== plan.revision
      ? planChangedReason(plan.revision)
      : f.revising
        ? REVISE_SENT_REASON
        : undefined;
  const approve: StageAction = {
    kind: "approve",
    label:
      plan.shape === "CHILDREN" ? "Approve & queue subtasks" : "Approve & run",
    hint: `Approve revision ${shown} of the plan`,
    primary: true,
    disabled: held,
  };
  const main: StageAction[] = [approve];
  if (answered(f) && plan.keptAt === null) {
    main.push({
      kind: "keepPlan",
      label: "Keep for later",
      hint: `Keep revision ${shown} undecided: the task goes back to the backlog`,
      disabled: held,
    });
  }
  const more: StageAction[] = [compareAction(shown, plan.revision)];
  if (start) {
    more.push(RUN_WITHOUT_PLAN);
  }
  if (answered(f)) {
    more.push(DISCARD_PLAN);
  }
  return { main, more };
}

function runStage(f: ActionFacts): StageAction[] {
  const main: StageAction[] = [];
  if (f.live) {
    main.push({
      kind: "liveLog",
      label: "Live log",
      hint: "Scroll to the live run's output in the thread",
    });
  }
  const cancel = has(f.commands, "cancelTask");
  if (cancel) {
    const label = f.task.status === "QUEUED" ? "Cancel start" : "Stop run";
    main.push({
      kind: "stopRun",
      label,
      hint: cancel.hint,
      danger: true,
      command: cancel,
    });
  }
  // A queued task offers its cancel, not a second start.
  if (!cancel && has(f.commands, START_SLOT)) {
    main.push(startAction(f, RUN_AGAIN));
  }
  return main;
}

function pullRequestLinks(f: ActionFacts): StageAction[] {
  return f.pullRequests.map((pr) => ({
    kind: "pullRequest",
    label: `${pr.repository}#${pr.number}`,
    hint: "Open the pull request on GitHub",
    href: pr.url,
  }));
}

/** At Review, the pull request links, then Stop run while a run of the task (a follow-up, a review) is live, else Run again where a start applies. */
function reviewStage(f: ActionFacts): StageAction[] {
  const links = pullRequestLinks(f);
  const cancel = has(f.commands, "cancelTask");
  if (cancel) {
    return [...links, { kind: "stopRun", label: "Stop run", hint: cancel.hint, danger: true, command: cancel }];
  }
  return has(f.commands, START_SLOT) ? [...links, startAction(f, RUN_AGAIN)] : links;
}

/** The auto-merge toggles: before a run, the run settings panel holds the toggle instead. */
const AUTO_MERGE: RowCommand[] = ["mergeWhenGreen", "cancelMergeWhenGreen"];

/** The row commands no button of the stepper or the Task menu sends, as More items; before the Run stage (Draft, Plan), no auto-merge toggle, which the run settings panel holds. */
function leftovers(commands: RowCommandSpec[], stage: Stage): StageAction[] {
  const beforeRun = stage === "DRAFT" || stage === "PLAN";
  return commands
    .filter(
      (c) =>
        !PLACED.includes(c.command) &&
        !(beforeRun && AUTO_MERGE.includes(c.command)),
    )
    .map((c) => ({
      kind: "command",
      label: c.label,
      hint: c.hint,
      command: c,
    }));
}

/**
 * The stepper's actions at the task's stage: at Draft, Plan this task
 * (disabled with its reason where Gordon would refuse it) and Skip to
 * Run; at Plan, Approve and Keep for later, with Compare revisions, Run
 * without the plan and Discard in More, while the plan awaits the
 * owner's decision, each acting on the revision shown (Approve and Keep
 * disabled on an older one, which a later revision replaced, and while
 * a Revise sent is not yet reflected), else Skip
 * to Run; at Run, Live log and Stop run
 * (Cancel start for a queued one); at Review, the pull request links,
 * and Stop run while a run of the task is live there (a follow-up, a
 * review); at Run and Review, Run again instead when the task can be started again
 * (back in the backlog after a run), each a Start when unblocked while an
 * open task blocks it; at Done or Won't do, nothing. An
 * archived or deleted task offers only its pull request links.
 */
export function stageActions(f: ActionFacts): StageActions {
  if (f.task.archived || f.task.deleted) {
    return { main: f.stage === "REVIEW" ? pullRequestLinks(f) : [], more: [] };
  }
  const rest = leftovers(f.commands, f.stage);
  switch (f.stage) {
    case "DRAFT": {
      const main = [planAction(f)];
      if (has(f.commands, START_SLOT)) {
        main.push(startAction(f, SKIP_TO_RUN));
      }
      return { main, more: rest };
    }
    case "PLAN": {
      const p = planStage(f);
      return { main: p.main, more: [...p.more, ...rest] };
    }
    case "RUN":
      return { main: runStage(f), more: rest };
    case "REVIEW":
      return { main: reviewStage(f), more: rest };
    default:
      return { main: [], more: rest };
  }
}

/** The outbox slots of the plan commands the stepper sends. */
export const APPROVE_PLAN_SLOT = "approvePlan";
export const KEEP_PLAN_SLOT = "keepPlan";
export const DISCARD_PLAN_SLOT = "cancelPlanning";

/** The slots whose refusals read as a plan command's (plan.ts planRefusalText): plan changed, already approved, in progress. */
export const PLAN_SLOTS: readonly string[] = [
  APPROVE_PLAN_SLOT,
  KEEP_PLAN_SLOT,
];

/** The outbox slot an action's command is sent under, so its button waits while it is on its way; undefined for one that sends nothing (a link, Live log, Skip to Run, which opens the run settings). */
export function actionSlot(a: StageAction): string | undefined {
  switch (a.kind) {
    case "plan":
      return PLAN_NOW_SLOT;
    case "approve":
      return APPROVE_PLAN_SLOT;
    case "keepPlan":
      return KEEP_PLAN_SLOT;
    case "discardPlan":
      return DISCARD_PLAN_SLOT;
    case "stopRun":
    case "command":
      return a.command?.command;
    default:
      return undefined;
  }
}

/** The labels of the actions whose slot is busy: the stepper's buttons and items that wait. */
export function busyActions(
  actions: StageActions,
  busy: ReadonlySet<string>,
): Set<string> {
  return new Set(
    [...actions.main, ...actions.more]
      .filter((a) => {
        const slot = actionSlot(a);
        return slot !== undefined && busy.has(slot);
      })
      .map((a) => a.label),
  );
}
