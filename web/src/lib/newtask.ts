// Task creation's data: what a new task may take in each project, the
// quick-add line as the API parses it (the grammar lives in Go, behind
// parseQuickAdd: nothing here reads a token), and the createTask mutation,
// which takes typed fields only.
import { graphql, type Fetch } from "./api";
import { outcomeFrom, type ApiOutcome, type Outcome } from "./commands";
import { modeLabel, type OpsTarget, type TaskMode } from "./inbox";
import { DEFAULT_PRIORITY, type TaskPriority } from "./priority";
import type { AccountChoice, CoreChoice, MemoryChoice } from "./thread";
import { uploadFile, type UploadReceipt } from "./uploads";

export const OPTIONS_QUERY = `query NewTaskOptions {
  newTaskOptions {
    project defaultAgent defaultMode defaultEffort modes defaultAutoMerge opsTargets
    agents { name efforts accounts { name default } }
    cores { name cores default }
    memory { name memory default }
  }
}`;

export const PARSE_QUERY = `query ParseQuickAdd($line: String!, $project: String) {
  parseQuickAdd(line: $line, project: $project) {
    line title project agent mode effort cores memory local manualSteps autoMerge ok problems
    relations { kind task title }
    chips { kind start end text value detail error }
  }
}`;

export const CREATE_MUTATION = `mutation CreateTask($project: String!, $key: String!, $title: String!, $description: String, $fields: NewTaskFields) {
  createTask(project: $project, key: $key, title: $title, description: $description, fields: $fields) {
    project command duplicate
  }
}`;

/** The tasks a relation may name: every project's board, each column's
 * most recent tasks. */
export const TASKS_QUERY = `query RelationTasks {
  board(project: null) {
    columns { tasks { id project title status } }
    needsApproval { tasks { id project title status } }
    planningLane { tasks { id project title status } }
    blocked { tasks { id project title status } }
  }
}`;

export const TASK_QUERY = `query RelationTask($id: ID!) {
  task(id: $id) { id project title status }
}`;

/** The API's bound on a new task's relations. */
export const MAX_RELATIONS = 16;
/** The API's bound on a quick-add line, in bytes. */
export const MAX_LINE_BYTES = 2048;
/** How long the line rests before it is parsed again. */
export const PARSE_DELAY_MS = 150;
/** How long typing pauses before the task picker searches. */
export const SEARCH_DEBOUNCE_MS = 250;
/** The most tasks the relation picker lists for a search. */
export const PICKER_ROWS = 8;
/** Where the project of the last task created is kept, as the next
 * quick-add line's project. */
export const PROJECT_STORAGE_KEY = "gordon.newtask.project";

export interface NewTaskAgent {
  name: string;
  efforts: string[];
  /** The accounts a task of the agent may choose; empty when its runner lists none. */
  accounts: AccountChoice[];
}

export interface NewTaskProject {
  project: string;
  /** Null when the project's settings name an agent no longer configured. */
  defaultAgent: string | null;
  defaultMode: TaskMode;
  defaultEffort: string | null;
  modes: TaskMode[];
  /** The targets an OPS task of the project may take; empty when none
   * covers it (and modes lacks OPS). */
  opsTargets: OpsTarget[];
  /** Whether a new task takes auto merge unless it turns it off (an
   * auto-merge label and its creator are configured). */
  defaultAutoMerge: boolean;
  agents: NewTaskAgent[];
  cores: CoreChoice[];
  memory: MemoryChoice[];
}

export type ChipKind =
  "PROJECT" | "AGENT" | "MODE" | "FLAG" | "EFFORT" | "CORES" | "MEMORY" | "RELATION";
export type RelationKind = "PARENT" | "BLOCKED_BY" | "RELATED";
export const RELATION_KINDS: RelationKind[] = [
  "PARENT",
  "BLOCKED_BY",
  "RELATED",
];
export const RELATION_LABELS: Record<RelationKind, string> = {
  PARENT: "Parent",
  BLOCKED_BY: "Blocked by",
  RELATED: "Related",
};

export interface Chip {
  kind: ChipKind;
  /** Where the token sits in the line, in UTF-16 code units (a string's
   * indices), end exclusive. */
  start: number;
  end: number;
  text: string;
  value: string | null;
  detail: string | null;
  /** Why the token names nothing; the line cannot be saved with it. */
  error: string | null;
}

export interface QuickAdd {
  /** The line this parse is of. */
  line: string;
  title: string;
  project: string | null;
  agent: string | null;
  mode: TaskMode | null;
  effort: string | null;
  cores: string | null;
  memory: string | null;
  local: boolean;
  manualSteps: boolean;
  /** Auto merge: its pull request is merged once its checks and reviews pass. */
  autoMerge: boolean;
  relations: { kind: RelationKind; task: string; title: string }[];
  chips: Chip[];
  problems: string[];
  ok: boolean;
}

export interface RelationTask {
  id: string;
  project: string;
  title: string;
  status: string;
}

export interface DraftRelation {
  kind: RelationKind;
  task: string;
  title: string;
}

/** How the agent select's none reads when the project has no default agent. */
export const NO_DEFAULT_AGENT = "Default (none configured)";
/** How a no-choice option reads when nothing is configured as its default. */
export const NO_DEFAULT = "Default";

/** A task being written in the form. '' is the project's default (the
 * agent's own, for an effort). */
export interface Draft {
  project: string;
  title: string;
  description: string;
  agent: string;
  mode: TaskMode;
  /** An OPS task's target; '' for any other mode. */
  opsTarget: OpsTarget | "";
  effort: string;
  /** Empty takes the project's default resource choice. */
  cores: string;
  memory: string;
  /** The account's name; empty takes the agent's runner's default account. */
  account: string;
  local: boolean;
  manualSteps: boolean;
  /** Auto merge: its pull request is merged once its checks and reviews pass. */
  autoMerge: boolean;
  /** The owner's priority of the task; unset (or normal) leaves it normal. */
  priority?: TaskPriority;
  relations: DraftRelation[];
  /** The files attached, each stored already (uploads.ts). */
  attachments: UploadReceipt[];
  /** The message the task is branched from (an entry of the thread of
   * parent, a Gordon task id); sent while parent is still the draft's one
   * parent (branch.ts isBranch). */
  branchedFrom?: { entry: string; parent: string };
}

export interface CreateReceipt {
  project: string;
  command: string;
  duplicate: boolean;
}

export async function loadOptions(fetchFn: Fetch): Promise<NewTaskProject[]> {
  return (
    await graphql<{ newTaskOptions: NewTaskProject[] }>(fetchFn, OPTIONS_QUERY)
  ).newTaskOptions;
}

export async function parseLine(
  fetchFn: Fetch,
  line: string,
  project: string | null,
): Promise<QuickAdd> {
  return (
    await graphql<{ parseQuickAdd: QuickAdd }>(fetchFn, PARSE_QUERY, {
      line,
      project,
    })
  ).parseQuickAdd;
}

/** Every project's most recent tasks (the ones awaiting approval first, then the ones being planned, then the blocked ones), for the relation picker. */
export async function loadRelationTasks(
  fetchFn: Fetch,
): Promise<RelationTask[]> {
  const data = await graphql<{
    board: {
      columns: { tasks: RelationTask[] }[];
      needsApproval: { tasks: RelationTask[] };
      planningLane: { tasks: RelationTask[] };
      blocked: { tasks: RelationTask[] };
    };
  }>(fetchFn, TASKS_QUERY);
  return [
    ...data.board.needsApproval.tasks,
    ...data.board.planningLane.tasks,
    ...data.board.blocked.tasks,
    ...data.board.columns.flatMap((c) => c.tasks),
  ];
}

/** The task of a Gordon id; null when there is none. */
export async function loadRelationTask(
  fetchFn: Fetch,
  id: string,
): Promise<RelationTask | null> {
  return (
    await graphql<{ task: RelationTask | null }>(fetchFn, TASK_QUERY, { id })
  ).task;
}

/** The new-task views' Plan (the form's primary action, the quick-add
 * line's Ctrl+Enter), beside saving for later (false)
 * and Dispatch (true): the task is created as a DO task and its
 * project Session is asked for a plan revision to review (Task.planning);
 * nothing is started. */
export const PLAN_NOW = "plan-now";

/** How a new task is stored: for later, sent now, or planned now. */
export type Send = boolean | typeof PLAN_NOW;

/** Whether a task of project o may be asked first: only in a project with an ask lane. */
export function askFirstOffered(o: NewTaskProject | undefined): boolean {
  return o?.modes.includes("ASK") ?? false;
}

/** Whether a task of project o may be planned now: only in a project
 * with an ask lane (the same condition as askFirstOffered; its project
 * Session is what drafts the plan). */
export function planNowOffered(o: NewTaskProject | undefined): boolean {
  return askFirstOffered(o);
}

/** The longest title, in UTF-8 bytes, Gordon gives an ask-first task
 * from its description (event.MaxSubtaskTitle). */
export const MAX_ASK_FIRST_TITLE_BYTES = 250;

/** What ends a title Gordon cut (event's titleEllipsis). */
const TITLE_ELLIPSIS = "…";

/** line cut as Gordon cuts an ask-first title (event.AskFirstTitle):
 * past MAX_ASK_FIRST_TITLE_BYTES, on a character boundary, with an ellipsis. */
export function cutTitle(line: string): string {
  const encoder = new TextEncoder();
  const bytes = encoder.encode(line);
  if (bytes.length <= MAX_ASK_FIRST_TITLE_BYTES) {
    return line;
  }
  let cut = MAX_ASK_FIRST_TITLE_BYTES - encoder.encode(TITLE_ELLIPSIS).length;
  while (cut > 0 && (bytes[cut] & 0xc0) === 0x80) {
    cut--;
  }
  return new TextDecoder().decode(bytes.subarray(0, cut)).trim() + TITLE_ELLIPSIS;
}

/** The title a stored draft's notice names: its own, else the first
 * non-blank line of its description, cut as Gordon cuts it (the title
 * Gordon gives an ask-first task). */
export function noticeTitle(draft: Draft): string {
  const title = draft.title.trim();
  if (title !== "") {
    return title;
  }
  return cutTitle(draft.description.split("\n").map((l) => l.trim()).find((l) => l !== "") ?? "");
}

/** draft for the full form's one idea field: a title it carries (from a
 * quick-add line's chips) folds into the idea text, as its first line,
 * so the form shows the whole text to edit; noticeTitle then derives the
 * same title back from it. A draft with no title is unchanged. */
export function foldTitle(draft: Draft): Draft {
  const title = draft.title.trim();
  if (title === "") {
    return draft;
  }
  const description = draft.description.trim() === "" ? title : `${title}\n\n${draft.description}`;
  return { ...draft, title: "", description };
}

export interface CreateVariables extends Record<string, unknown> {
  fields: Record<string, unknown>;
}

/** The mutation's variables for draft under key: a field left at its
 * default is left out, so the worker takes the project's own when it
 * decides. send is true for Dispatch (or the quick-add line's
 * Shift+Enter, in the line's mode), or PLAN_NOW (no mode is sent, Gordon makes the task a DO
 * task and its text goes to the project Session as a planning request). */
export function createVariables(
  draft: Draft,
  key: string,
  send: Send,
): CreateVariables {
  const fields: Record<string, unknown> = {
    local: draft.local,
    manualSteps: draft.manualSteps,
    autoMerge: draft.autoMerge,
  };
  if (send === PLAN_NOW) {
    fields.planNow = true;
  } else {
    fields.mode = draft.mode;
    fields.send = send;
  }
  if (send !== PLAN_NOW && draft.mode === "OPS" && draft.opsTarget !== "") {
    fields.opsTarget = draft.opsTarget;
  }
  if (draft.agent !== "") {
    fields.agent = draft.agent;
  }
  if (draft.effort !== "") {
    fields.effort = draft.effort;
  }
  if (draft.cores !== "") {
    fields.cores = draft.cores;
  }
  if (draft.memory !== "") {
    fields.memory = draft.memory;
  }
  if (draft.account !== "") {
    fields.account = draft.account;
  }
  if (draft.priority !== undefined && draft.priority !== DEFAULT_PRIORITY) {
    fields.priority = draft.priority;
  }
  if (draft.relations.length > 0) {
    fields.relations = draft.relations.map((r) => ({
      kind: r.kind,
      other: r.task,
    }));
  }
  if (draft.attachments.length > 0) {
    fields.attachments = draft.attachments.map((a) => a.id);
  }
  const parents = draft.relations.filter((r) => r.kind === "PARENT");
  if (
    draft.branchedFrom &&
    parents.length === 1 &&
    parents[0].task === draft.branchedFrom.parent
  ) {
    fields.branchedFrom = draft.branchedFrom.entry;
  }
  return {
    project: draft.project,
    key,
    title: noticeTitle(draft),
    description: draft.description,
    fields,
  };
}

export async function createTask(
  fetchFn: Fetch,
  draft: Draft,
  key: string,
  send: Send,
): Promise<CreateReceipt> {
  const data = await graphql<{ createTask: CreateReceipt }>(
    fetchFn,
    CREATE_MUTATION,
    createVariables(draft, key, send),
  );
  return data.createTask;
}

export const CREATE_OUTCOME_QUERY = `query CreateTaskOutcome($project: String!, $key: String!) {
  createTaskOutcome(project: $project, key: $key) { state unchanged reason task }
}`;

/** What became of the createTask stored in project under key: recorded once the task is created. */
export async function createOutcome(
  fetchFn: Fetch,
  project: string,
  key: string,
): Promise<Outcome> {
  const data = await graphql<{ createTaskOutcome: ApiOutcome }>(
    fetchFn,
    CREATE_OUTCOME_QUERY,
    { project, key },
  );
  return outcomeFrom(data.createTaskOutcome);
}

/** The project's options; undefined for one the API does not list. */
export function projectOptions(
  options: NewTaskProject[],
  project: string,
): NewTaskProject | undefined {
  return options.find((o) => o.project === project);
}

/** The efforts agent takes ('' is the project's default agent). */
export function effortsOf(
  options: NewTaskProject | undefined,
  agent: string,
): string[] {
  const name = agent === "" ? options?.defaultAgent : agent;
  return options?.agents.find((a) => a.name === name)?.efforts ?? [];
}

/** The accounts the draft's agent (the project's default for none) lets a task choose. */
export function accountsOf(
  options: NewTaskProject | undefined,
  agent: string,
): AccountChoice[] {
  const name = agent === "" ? options?.defaultAgent : agent;
  return options?.agents.find((a) => a.name === name)?.accounts ?? [];
}

/** An empty draft in project, at its defaults. */
export function emptyDraft(
  options: NewTaskProject[],
  project: string | null,
): Draft {
  const o = (project && projectOptions(options, project)) || options[0];
  return {
    project: o?.project ?? "",
    title: "",
    description: "",
    agent: "",
    mode: o?.defaultMode ?? "DO",
    opsTarget: "",
    effort: "",
    cores: "",
    memory: "",
    account: "",
    local: false,
    manualSteps: false,
    autoMerge: o?.defaultAutoMerge ?? false,
    relations: [],
    attachments: [],
  };
}

/** The value a chip of kind set on the line; null when no token did (the
 * parse's own field then holds the project's default). */
function chipValue(parse: QuickAdd, kind: ChipKind): string | null {
  return (
    parse.chips.find((c) => c.kind === kind && c.error === null)?.value ?? null
  );
}

/** The draft a parsed line is: what its tokens set, the project's
 * defaults for the rest (an agent or effort no token set stays the
 * default, decided when the task is created). */
export function draftOf(parse: QuickAdd, options: NewTaskProject[]): Draft {
  const draft = emptyDraft(options, parse.project);
  return {
    ...draft,
    title: parse.title,
    agent: chipValue(parse, "AGENT") ?? "",
    mode: parse.mode ?? draft.mode,
    effort: chipValue(parse, "EFFORT") ?? "",
    cores: chipValue(parse, "CORES") ?? "",
    memory: chipValue(parse, "MEMORY") ?? "",
    local: parse.local,
    manualSteps: parse.manualSteps,
    autoMerge: parse.autoMerge,
    relations: parse.relations.map((r) => ({
      kind: r.kind,
      task: r.task,
      title: r.title,
    })),
  };
}

/** The effort a task of agent ('' for the project's default) takes
 * without one: the project's default effort when agent is the project's
 * default agent, else null. */
export function defaultEffortOf(options: NewTaskProject | undefined, agent: string): string | null {
  return agent === "" || agent === options?.defaultAgent ? (options?.defaultEffort ?? null) : null;
}

/** A draft's choice among choices: '' (none) for one no longer listed
 * and for the configured default, which none already reads as. */
function settledChoice(choices: readonly { name: string; default: boolean }[], name: string): string {
  const choice = choices.find((c) => c.name === name);
  return choice && !choice.default ? name : "";
}

/** The draft after its project, agent or mode changed: a mode the
 * project does not take becomes its default, an effort the agent does
 * not take the default, and an OPS task's target one of the project's
 * (its first when the draft's is none of them; '' for another mode). An
 * agent, effort, cores, memory or account equal to the default becomes
 * none (''): its select reads none as the default's value and offers the
 * default no option of its own. */
export function settle(draft: Draft, options: NewTaskProject[]): Draft {
  const o = projectOptions(options, draft.project);
  if (!o) {
    return draft;
  }
  const mode = o.modes.includes(draft.mode) ? draft.mode : o.defaultMode;
  const opsTarget = opsTargetOf(mode, draft.opsTarget, o.opsTargets);
  const agent = draft.agent === o.defaultAgent ? "" : draft.agent;
  const effort = effortsOf(o, agent).includes(draft.effort) && draft.effort !== defaultEffortOf(o, agent)
    ? draft.effort
    : "";
  const cores = settledChoice(o.cores, draft.cores);
  const memory = settledChoice(o.memory, draft.memory);
  const account = settledChoice(accountsOf(o, agent), draft.account);
  return { ...draft, agent, mode, opsTarget, effort, cores, memory, account };
}

/** The modes the new-task form makes: a code (DO) task, or an OPS task
 * with the target its Ops target select picked. */
const FORM_MODES: readonly TaskMode[] = ["DO", "OPS"];

/** draft as the new-task form holds it: a mode the form does not make
 * (chat, which only the quick-add line's *chat token makes) becomes DO,
 * with no ops target. The form always sends its mode, so a project whose
 * default mode is chat still gets a code task from it. */
export function formDraft(draft: Draft): Draft {
  return formTakes(draft.mode) ? draft : { ...draft, mode: "DO", opsTarget: "" };
}

/** Whether the new-task form makes a task of mode (DO or OPS: not chat). */
export function formTakes(mode: TaskMode): boolean {
  return FORM_MODES.includes(mode);
}

/** What the new-task form says of a quick-add line whose mode token
 * names a mode the form does not make: the form opens on a code task. */
export function formDropsMode(mode: TaskMode): string {
  return `*${modeLabel(mode)}: the form makes code and ops tasks; press Enter on the line to save a ${modeLabel(mode)} task.`;
}

/** The new-task form's draft after its Ops target select changed: a
 * target makes it an OPS task, none ('') a code (DO) task. */
export function withOpsTarget(draft: Draft, target: OpsTarget | ""): Draft {
  return { ...draft, mode: target === "" ? "DO" : "OPS", opsTarget: target };
}

/** The draft after its project changed: settled, and with the new
 * project's auto-merge default (its setting, else the global one). */
export function reproject(draft: Draft, options: NewTaskProject[]): Draft {
  const o = projectOptions(options, draft.project);
  return { ...settle(draft, options), autoMerge: o?.defaultAutoMerge ?? false };
}

/** The target an OPS task keeps among targets: its own, else the first;
 * '' for any other mode or when no target is offered. */
function opsTargetOf(
  mode: TaskMode,
  target: OpsTarget | "",
  targets: OpsTarget[],
): OpsTarget | "" {
  if (mode !== "OPS") {
    return "";
  }
  return target !== "" && targets.includes(target) ? target : (targets[0] ?? "");
}

/** draftProblem's answer for a blank idea. The new-task form only disables
 * its buttons on it, saying nothing; the quick-add bar, with no buttons to
 * disable, refuses the line with its parser's own reason. */
export const BLANK_IDEA = "Write the idea.";

/** Why draft cannot be stored as send says yet; '' when it can. The idea
 * (the title, else the description) must say something; an agent is
 * required only once send starts something (Dispatch, else Plan,
 * which checks its own project condition): Save for
 * later takes a project with no default agent all the same. */
export function draftProblem(draft: Draft, options: NewTaskProject[], send: Send = false): string {
  const o = projectOptions(options, draft.project);
  if (!o) {
    return "Pick a project.";
  }
  if (send === PLAN_NOW) {
    return planNowProblem(draft, o);
  }
  if (noticeTitle(draft) === "") {
    return BLANK_IDEA;
  }
  if (send !== false && draft.agent === "" && o.defaultAgent === null) {
    return `${o.project} has no default agent: pick one.`;
  }
  if (draft.mode === "OPS" && draft.opsTarget === "") {
    return "Pick an ops target.";
  }
  return "";
}

/** Why an ops draft cannot be planned: a plan takes a code task only. */
export const PLAN_OPS_PROBLEM = "Plan makes a code task: make it a code change.";

/** Why a draft of project o can be planned in no case: o has no ask lane
 * (its Session drafts the plan), or the draft is an ops task; '' when
 * neither holds. */
export function planBlocked(draft: Pick<Draft, "mode">, o: NewTaskProject): string {
  if (!planNowOffered(o)) {
    return `${o.project} has no chat lane: Plan needs one.`;
  }
  return draft.mode === "OPS" ? PLAN_OPS_PROBLEM : "";
}

/** Why draft cannot be planned now in project o; '' when it can. */
function planNowProblem(draft: Draft, o: NewTaskProject): string {
  const blocked = planBlocked(draft, o);
  if (blocked !== "") {
    return blocked;
  }
  if (noticeTitle(draft) === "") {
    return BLANK_IDEA;
  }
  if (draft.agent === "" && o.defaultAgent === null) {
    return `${o.project} has no default agent: pick one.`;
  }
  return "";
}

/** The line with chip's token made plain text: a backslash before its
 * sigil, which the parser drops, so the title keeps the word. */
export function withoutChip(line: string, chip: Chip): string {
  return `${line.slice(0, chip.start)}\\${line.slice(chip.start)}`;
}

/** The tokens of a parse that name nothing, as "text: why". */
export function flagged(parse: QuickAdd): string[] {
  return parse.chips
    .filter((c) => c.error !== null)
    .map((c) => `${c.text}: ${c.error}`);
}

/** Why a parsed line cannot be saved; [] when it can. */
export function lineProblems(parse: QuickAdd): string[] {
  return [...parse.problems, ...flagged(parse)];
}

/** The line's size as the API counts it. */
export function lineBytes(line: string): number {
  return new TextEncoder().encode(line).length;
}

/** The tasks matching what is typed in a relation picker: by id (#12 or
 * 12) or a part of the title, but those taken, the most rows first. */
export function matchTasks(
  tasks: RelationTask[],
  query: string,
  taken: string[],
): RelationTask[] {
  const q = query.trim().toLowerCase().replace(/^#/, "");
  if (q === "") {
    return [];
  }
  return tasks
    .filter(
      (t) =>
        !taken.includes(t.id) &&
        (t.id === q || t.title.toLowerCase().includes(q)),
    )
    .sort((a, b) => Number(b.id === q) - Number(a.id === q))
    .slice(0, PICKER_ROWS);
}

/** The Gordon id typed in a picker, when what is typed is one. */
export function typedId(query: string): string | null {
  const m = /^#?([1-9]\d{0,17})$/.exec(query.trim());
  return m ? m[1] : null;
}

/** What tells the owner the task is on its way. */
export function createdMessage(
  title: string,
  project: string,
  send: Send,
  duplicate: boolean,
): string {
  if (duplicate) {
    return `Gordon already had “${title}” from an earlier attempt: anything changed since was not sent.`;
  }
  const then = sentThen(send);
  return `“${title}” is on its way to ${project}: ${then}. It shows on the board once Gordon has created it.`;
}

/** What follows a stored task's creation, as its notice says it. */
export function sentThen(send: Send): string {
  if (send === PLAN_NOW) {
    return "its project Session drafts a plan for you to review";
  }
  return send ? "its first message follows" : "it waits in the backlog";
}

/** The project stored as the last one used; null when none is, or when
 * storage cannot be read. */
export function readProject(
  storage: Pick<Storage, "getItem"> | undefined,
): string | null {
  try {
    return storage?.getItem(PROJECT_STORAGE_KEY) ?? null;
  } catch {
    return null;
  }
}

export function storeProject(
  storage: Pick<Storage, "setItem"> | undefined,
  project: string,
): void {
  try {
    storage?.setItem(PROJECT_STORAGE_KEY, project);
  } catch {
    // Not kept: the next line names its project.
  }
}

/** What the task creation views read and send (the web API through fetch). */
export interface NewTaskApi {
  options(): Promise<NewTaskProject[]>;
  parse(line: string, project: string | null): Promise<QuickAdd>;
  create(draft: Draft, key: string, send: Send): Promise<CreateReceipt>;
  /** Stores a file to attach to a new task. */
  upload(file: File): Promise<UploadReceipt>;
  /** What became of the task stored in project under key (createTaskOutcome). */
  outcome(project: string, key: string): Promise<Outcome>;
  tasks(): Promise<RelationTask[]>;
  task(id: string): Promise<RelationTask | null>;
}

export function newTaskApi(fetchFn: Fetch): NewTaskApi {
  return {
    options: () => loadOptions(fetchFn),
    parse: (line, project) => parseLine(fetchFn, line, project),
    create: (draft, key, send) => createTask(fetchFn, draft, key, send),
    upload: (file) => uploadFile(fetchFn, file),
    outcome: (project, key) => createOutcome(fetchFn, project, key),
    tasks: () => loadRelationTasks(fetchFn),
    task: (id) => loadRelationTask(fetchFn, id),
  };
}

/** The message of a failure, as the views show it. */
export function failure(e: unknown): string {
  return e instanceof Error ? e.message : String(e);
}
