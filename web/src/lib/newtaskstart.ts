// The new-task dialog's Start at choice (Draft, Plan or Run) and its run
// settings: what each choice sends, why Plan is unavailable, the
// summary line, and the draft as the run settings panel edits it.
import { accountChoiceLabel, coresLabel, memoryLabel } from './resources';
import {
  accountsOf,
  defaultEffortOf,
  effortsOf,
  formDraft,
  PLAN_NOW,
  planBlocked,
  planNowOffered,
  settle,
  type Draft,
  type NewTaskProject,
  type Send,
} from './newtask';
import { kindOf, kindOptions, type RunSettings, type RunSettingsOptions } from './runsettings';

/** Where a new task starts: saved to the backlog, planned by its project Session, or run now. */
export type StartAt = 'draft' | 'plan' | 'run';

export const START_CHOICES: readonly StartAt[] = ['draft', 'plan', 'run'];

/** What createTask is sent for each choice (createVariables' send). */
export const START_SEND: Record<StartAt, Send> = { draft: false, plan: PLAN_NOW, run: true };

/** Each choice's card title. */
export const START_TITLES: Record<StartAt, string> = { draft: 'Draft', plan: 'Plan', run: 'Run' };

/** The primary button for each choice. */
export const START_BUTTONS: Record<StartAt, string> = {
  draft: 'Create',
  plan: 'Create & plan',
  run: 'Create & run',
};

/** What the run settings are for, beside their heading. */
export const RUN_SETTINGS_NOTE = "used by Run, or as the plan's defaults";

/** The draft card's line. */
export const DRAFT_TEXT = 'Saved to the backlog. Nothing starts.';

/** Why the Plan card is disabled for draft in project o (no ask lane, or an ops kind); '' when it
 * is offered. */
export function planUnavailable(draft: Draft, o: NewTaskProject | undefined): string {
  return o ? planBlocked(draft, o) : '';
}

/** The choice a form opens on: Plan where the project can plan, else Draft. */
export function initialStart(o: NewTaskProject | undefined): StartAt {
  return planNowOffered(o) ? 'plan' : 'draft';
}

/** The agent draft runs, by name: its own, else the project's default. */
export function agentNameOf(draft: Draft, o: NewTaskProject | undefined): string {
  return draft.agent === '' ? (o?.defaultAgent ?? 'the default agent') : draft.agent;
}

/** The Plan card's line. */
export function planText(o: NewTaskProject | undefined): string {
  return `The ${o?.project ?? 'project'} Session drafts a plan you approve.`;
}

/** The Run card's line. */
export function runText(draft: Draft, o: NewTaskProject | undefined): string {
  return `${agentNameOf(draft, o)} starts now. Settings below.`;
}

/** How the summary line names the effort when neither the task nor the project sets one. */
const DEFAULT_EFFORT = 'default effort';

/** The run settings' summary: kind · agent · effort · cores · memory · account, each resolved to
 * what the task takes; the effort is left out when the agent takes none, the account when its
 * runner lists none. */
export function settingsSummary(draft: Draft, o: NewTaskProject | undefined): string {
  const kind = kindOptions(o?.opsTargets ?? []).find((k) => k.value === kindOf(draft.mode, draft.opsTarget || null));
  const parts = [kind?.label ?? draft.mode.toLowerCase(), agentNameOf(draft, o)];
  if (effortsOf(o, draft.agent).length > 0) {
    parts.push(draft.effort || defaultEffortOf(o, draft.agent) || DEFAULT_EFFORT);
  }
  parts.push(coresLabel(o?.cores ?? [], draft.cores || null), memoryLabel(o?.memory ?? [], draft.memory || null));
  const accounts = accountsOf(o, draft.agent);
  if (accounts.length > 0) {
    parts.push(accountChoiceLabel(accounts, draft.account || null));
  }
  return parts.join(' · ');
}

/** draft's settings as the run settings panel edits them. */
export function draftSettings(draft: Draft): RunSettings {
  return {
    kind: kindOf(draft.mode, draft.opsTarget || null),
    agent: draft.agent,
    effort: draft.effort,
    cores: draft.cores,
    memory: draft.memory,
    account: draft.account,
    local: draft.local,
    autoMerge: draft.autoMerge,
  };
}

/** draft with the panel's settings, settled for its project: a kind none of the project's kinds
 * names keeps the draft's own. */
export function withSettings(draft: Draft, settings: RunSettings, options: NewTaskProject[]): Draft {
  const o = options.find((p) => p.project === draft.project);
  const kind = kindOptions(o?.opsTargets ?? []).find((k) => k.value === settings.kind);
  const next: Draft = {
    ...draft,
    mode: kind?.mode ?? draft.mode,
    opsTarget: kind ? (kind.opsTarget ?? '') : draft.opsTarget,
    agent: settings.agent,
    effort: settings.effort,
    cores: settings.cores,
    memory: settings.memory,
    account: settings.account,
    local: settings.local,
    autoMerge: settings.autoMerge,
  };
  return formDraft(settle(next, options));
}

/** What the panel offers a new task of project o: every setting, none locked (a new task takes
 * them all through createTask); the accounts follow the agent picked in the panel. */
export function newTaskSettingsOptions(o: NewTaskProject | undefined): RunSettingsOptions {
  return {
    kinds: kindOptions(o?.opsTargets ?? []),
    agents: (o?.agents ?? []).map((a) => a.name),
    efforts: (a) => effortsOf(o, a),
    cores: o?.cores ?? [],
    memory: o?.memory ?? [],
    accounts: [],
    accountsFor: (a) => accountsOf(o, a),
    locked: {},
  };
}
