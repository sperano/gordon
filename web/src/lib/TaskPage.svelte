<script lang="ts">
	// The task thread page: the header, the transcript with each run's
	// output where it started (the live one streaming), the runs and the
	// tasks around it on the side, and under the thread the reply box and
	// the one-click commands. The task query reads it once; the task's event
	// stream keeps it current, and brings what became of what was sent. The
	// header and the reply box set the task's relations, and any message
	// can be branched into a subtask; a relation is drawn once Gordon's own
	// rows hold it, so the page reads its surroundings again while
	// one it sent is not shown yet. A chat task's page (the global chat's
	// at /chat, a project's at /chat/{project}) keeps the thread, the reply
	// box (ask alone), retract and retry, attachments and branching (into a
	// new task), with GlobalChatHeader or ProjectChatHeader in place of
	// everything else a project's task has (a project chat keeps the
	// proposals its asks filed, for the owner's go), and opens scrolled to
	// its end: the latest message and the reply box.
	import { onMount, tick, untrack } from 'svelte';
	import BranchDialog from './BranchDialog.svelte';
	import { branchesOf, branchKey, type SentBranch } from './branch';
	import CommandRow from './CommandRow.svelte';
	import RunSettingsPanel from './RunSettingsPanel.svelte';
	import StageStepper from './StageStepper.svelte';
	import TaskMenu from './TaskMenu.svelte';
	import { firstOpenBlocker, liveTaskRun, stageOf, taskRuns, stageSteps, type Stage, type StageFacts } from './stage';
	import { composerVerb, reviseHint, revisable, type ComposerAction } from './composer';
	import {
		APPROVE_PLAN_SLOT,
		busyActions,
		DISCARD_PLAN_SLOT,
		KEEP_PLAN_SLOT,
		stageActions,
		TASK_MENU_COMMANDS,
		type StageAction
	} from './stageactions';
	import { kindOptions, sendSettings, taskLocks, taskSettings, type RunSettings, type RunSettingsOptions } from './runsettings';
	import GlobalChatHeader from './GlobalChatHeader.svelte';
	import ProjectChatHeader from './ProjectChatHeader.svelte';
	import { SWITCH_POLL_MS, type GlobalChatApi } from './globalchat';
	import type { ProjectChatApi } from './projectchat';
	import { ChatReadMarker, type MarkChatRead } from './chatreads';
	import ReplyBox from './ReplyBox.svelte';
	import TaskDescription from './TaskDescription.svelte';
	import { descriptionEditable, type DescriptionsApi } from './description';
	import RunBlock from './RunBlock.svelte';
	import WaitingRun from './WaitingRun.svelte';
	import TaskHeader from './TaskHeader.svelte';
	import PlanPane from './PlanPane.svelte';
	import PlanPanel from './PlanPanel.svelte';
	import { defaultView, settlePane, shownRevision, stepView, THREAD_VIEW, type PaneState, type PaneView } from './plantabs';
	import { draftOf } from './draft';
	import DraftView from './DraftView.svelte';
	import { NO_PICKS, picksFor, planApprovalChoices, type RevisionPicks } from './planpicks';
	import PlanningPanel from './PlanningPanel.svelte';
	import TaskProposals from './TaskProposals.svelte';
	import TaskSidebar from './TaskSidebar.svelte';
	import TaskTabs from './TaskTabs.svelte';
	import ThreadEntry from './ThreadEntry.svelte';
	import { draftEntry } from './drafts';
	import {
		AGENT_SLOT,
		commandDecided,
		MOVE_SLOT,
		ACCOUNT_SLOT,
		accountChangeLabel,
		RESOURCES_SLOT,
		resourcesChangeable,
		resourcesLabel,
		type ResourceChoice,
		moveTargets,
		doHint,
		MODE_LABELS,
		progressOf,
		autoMergeSent,
		CANCEL_MERGE_WHEN_GREEN,
		MERGE_WHEN_GREEN,
		pageCommands,
		planningHeldStart,
		onlyMovedRuns,
		PLAN_NOW_SLOT,
		PLAN_NOW_COMMAND,
		ROW_COMMANDS,
		START_SLOT,
		AUTO_MERGE_ON,
		rowCommands,
		planNowRecorded,
		startRecorded,
		sentThroughGordon,
		type AutoMergeSend,
		type CommandsApi,
		type MessageMode,
		type Progress,
		type RowCommandSpec
	} from './commands';
	import { APP_TITLE, CLOCK_MS } from './inbox';
	import { planNowOffered, planningStamp } from './planning';
	import { MODE_SLOT, type ModeChoice } from './taskmode';
	import { askFirstOffered, effortsOf, projectOptions, type NewTaskApi, type NewTaskProject, type RelationTask } from './newtask';
	import { CREATED_NOTICE_MS } from './newtaskoutcome';
	import type { AttachApi } from './attachments';
	import { attachmentSources } from './descriptionimages';
	import type { PasteTarget } from './pasteattach.svelte';
	import type { PriorityApi, PriorityState } from './priority';
	import type { TagsApi, TagsState } from './tags';
	import type { TitleApi, TitleState } from './title';
	import type { SnoozeApi, SnoozeState } from './snooze';
	import type { ShownChange } from './RelationChanges.svelte';
	import {
		changeLabel,
		changeOf,
		changeState,
		undecided,
		RELATION_POLL_LIMIT_MS,
		RELATION_POLL_MS,
		RELATION_SLOT,
		relationProblem,
		relationSlot,
		taskSearch,
		type EditKind,
		type RelationChange,
		type RelationsApi
	} from './relations';
	import type { Decision, DecisionReceipt } from './subtasks';
	import { commandFadeMs, Outbox, pollStored, STORED_OUTCOME_POLL_MS } from './outbox.svelte';
	import { openTaskStream, type OpenSource, type ProbeStream, type StreamStatus } from './taskstream';
	import {
		awaitingPod,
		liveRuns,
		placeRuns,
		WAITING_POD_POLL_LIMIT_MS,
		WAITING_POD_POLL_MS
	} from './placeruns';
	import { approvalEnded, firstNewRun, itemKey, lastRunKey, runKeys } from './followrun';
	import { isChat, isGlobalChat, type Entry, type RunEventPage, type TaskSummary, type Thread, type ThreadSide } from './thread';
	import { withoutRedundantCreationAsk } from './creationask';
	import { withoutRedundantPlanNow } from './planningentries';
	import { withoutHiddenNotices } from './hiddennotices';
	import { ThreadState, type Defer } from './threadstate.svelte';
	import { loadHidePRNotices, saveHidePRNotices, shownItems } from './threadprefs';
	import { localStore } from './theme';
	import { planAwaitsDecision, type PlanRevision } from './plan';

	interface Props {
		id: string;
		/** Reads the thread (loadThread bound to fetch); null for no such task. */
		load: (id: string) => Promise<Thread | null>;
		/** Reads what surrounds the thread again (loadSide bound to fetch). */
		loadSide: (id: string) => Promise<ThreadSide | null>;
		/** Reads a page of a run's stored events (loadRunEvents bound to fetch). */
		loadEvents: (uid: string, after: number) => Promise<RunEventPage>;
		/** Opens the task's event stream (an EventSource by default). */
		openSource?: OpenSource;
		/** Asks a refused stream's status (a GET by default). */
		probeStream?: ProbeStream;
		/** Delays the rendering of streamed run events (tests render at once). */
		defer?: Defer;
		/** Sends the reply box's messages and the commands; without it the page only reads. */
		commands?: CommandsApi;
		/** A fresh idempotency key for each message and command. */
		newKey?: () => string;
		/** Sets the task's relations; without it they are only read. */
		relations?: RelationsApi;
		/** Sends the owner's go or no-go on agent subtasks (sendDecision bound to fetch). */
		decide?: (decision: Decision, id: string, key: string, proposals: string[]) => Promise<DecisionReceipt>;
		/** Finds the tasks to relate and creates the subtasks branched from a message. */
		tasks?: NewTaskApi;
		/** Edits the task's description; without it the description is only read. */
		descriptions?: DescriptionsApi;
		/** Attaches files to the task; without it its attachments are only listed. */
		attach?: AttachApi;
		/** Snoozes the task; without it the snooze is only shown. */
		snooze?: SnoozeApi;
		/** Sets the task's priority; without it the priority is only shown. */
		priority?: PriorityApi;
		/** Sets the task's tags; without it the tags are only shown. */
		tags?: TagsApi;
		/** Edits the task's title; without it the title is only shown. */
		titles?: TitleApi;
		/** How often the page reads its surroundings again while a relation or a decision it sent is not shown. */
		relationPollMs?: number;
		/** How often it asks what became of a command the transcript holds nothing of yet. */
		outcomePollMs?: number;
		/** How often it reads its runs again while a run waits for output with no pod named yet. */
		podPollMs?: number;
		/** How long it does so at most. */
		podPollLimitMs?: number;
		/** The clock the entries' ages are read from. */
		now?: () => number;
		/** How often the ages are read again. */
		clockMs?: number;
		/** Reports the loaded task's project to the shell (not the global chat's, which is no project's). */
		onproject?: (project: string) => void;
		/** Reads the global chat's Session for its header. */
		globalChat?: GlobalChatApi;
		/** Reads a project chat's Session for its header. */
		projectChats?: ProjectChatApi;
		/** Marks a chat read through its last entry while the tab is visible; without it a chat is not marked. */
		markChatRead?: MarkChatRead;
		/** How often that header reads the Session again while it switches templates. */
		switchPollMs?: number;
		/** Where the owner's choice to hide the pull request notices is kept (localStorage). */
		store?: Storage;
	}

	let {
		id,
		load,
		loadSide,
		loadEvents,
		openSource,
		probeStream,
		defer,
		commands,
		newKey = () => crypto.randomUUID(),
		relations,
		decide,
		tasks,
		descriptions,
		attach,
		snooze,
		priority,
		tags,
		titles,
		relationPollMs = RELATION_POLL_MS,
		outcomePollMs = STORED_OUTCOME_POLL_MS,
		podPollMs = WAITING_POD_POLL_MS,
		podPollLimitMs = WAITING_POD_POLL_LIMIT_MS,
		now = Date.now,
		clockMs = CLOCK_MS,
		onproject,
		globalChat,
		projectChats,
		markChatRead,
		switchPollMs = SWITCH_POLL_MS,
		store = localStore()
	}: Props = $props();

	// svelte-ignore state_referenced_locally
	let hidePRNotices = $state(loadHidePRNotices(store));
	function setHidePRNotices(hide: boolean) {
		hidePRNotices = hide;
		saveHidePRNotices(store, hide);
	}

	/** The outbox slot of the reply box's messages; a command's is its name. */
	const MESSAGE_SLOT = 'message';
	const GLOBAL_CHAT_TITLE = 'Global chat';
	const GLOBAL_CHAT_OFF = "No message can be sent: Gordon's routing configuration has no global Session.";
	const PROJECT_CHAT_OFF = "No message can be sent: Gordon's routing configuration gives this project no chat Session.";
	const RETRACT_SLOT = 'retract:';
	/** A chat task's page title, undefined for a task (its own title). */
	function chatTitle(task: TaskSummary): string | undefined {
		if (isGlobalChat(task)) {
			return GLOBAL_CHAT_TITLE;
		}
		return isChat(task) ? `${task.project} chat` : undefined;
	}
	// svelte-ignore state_referenced_locally
	const outbox = new Outbox(newKey);
	// svelte-ignore state_referenced_locally
	const chatReads = markChatRead ? new ChatReadMarker(markChatRead) : undefined;

	let page = $state<ThreadState | undefined>();
	/** A chat task, the global chat's or a project's: its page hides what a project's task has. */
	const chat = $derived(page ? isChat(page.task) : false);
	/** Where the files pasted into the description or a message are attached: none on an archived task. */
	const pasteTarget = $derived<PasteTarget | undefined>(
		page && attach && !page.task.archived
			? {
					task: page.task.id,
					api: attach,
					attached: page.side.attachments.map((a) => a.id),
					onattached: () => page && refreshSide(page)
				}
			: undefined
	);
	/** The task's attached images, as the thread's messages name them. */
	const images = $derived(attachmentSources(page?.side.attachments ?? []));
	const globalChatPage = $derived(page ? isGlobalChat(page.task) : false);
	/** A chat's Session restart, offered while its chat takes an ask (it has a Session) and commands can be sent. */
	const restartChat = $derived(
		commands && page && chat && page.side.messageModes.includes('ASK')
			? (key: string) => commands.command('restartChatSession', id, key)
			: undefined
	);
	// svelte-ignore state_referenced_locally
	let clock = $state(now());
	let missing = $state(false);
	let error = $state<string | undefined>();
	/** The new-task options, for a plan's resolved agent and effort and the project's ask lane (Plan); undefined while not loaded. */
	let planOptions = $state<NewTaskProject[] | undefined>();
	/** The project planOptions was last loaded or attempted for, so a later move retries; a failure keeps it set so it is not retried in a loop. */
	let planOptionsProject = $state<string | undefined>();
	/** Whether Plan applies if the project has an ask lane, which only planOptions tells. */
	const planNowIfAskLane = $derived(
		page
			? planNowOffered(page.task, page.side.planning, {
					askLane: true,
					planApproved: page.side.planApproval !== null,
					hasRuns: taskRuns(page.side.runs).length > 0,
					onlyMovedRuns: onlyMovedRuns(page.side.runs)
				})
			: false
	);
	$effect(() => {
		const project = page?.task.project;
		if (project && (page?.side.plan || planNowIfAskLane || settingsFor || draftDo) && tasks && planOptionsProject !== project) {
			planOptionsProject = project;
			void tasks
				.options()
				.then((o) => (planOptions = o))
				.catch(() => undefined);
		}
	});
	const planProject = $derived(page ? projectOptions(planOptions ?? [], page.task.project) : undefined);
	let streamStatus = $state<StreamStatus>('connecting');
	let runErrors = $state<Record<string, string>>({});
	let closeStream: (() => void) | undefined;
	const loadingRuns = new Set<string>();
	let sideReading = false;
	let sideAgain = false;
	/** The snooze, priority, tags, title and description writes so far: a side read started before the latest one holds what it replaced. */
	let localWrites = 0;

	const items = $derived(
		page
			? placeRuns(
					withoutHiddenNotices(
						withoutRedundantPlanNow(page.task, withoutRedundantCreationAsk(page.task, page.entries))
					),
					[...page.runs.values()].map((v) => v.header),
					liveRuns(page.side.runs)
				)
			: []
	);
	const podAwaited = $derived(awaitingPod(items));

	const tracked = $derived(page ? outbox.tracked(page.entries) : []);
	// A message leaves the box's list once the transcript holds it: the thread shows it from there.
	const pendingMessages = $derived(tracked.filter((i) => i.slot === MESSAGE_SLOT && !i.inThread));
	/** The pending line's label of a Revise: the request of the plan's next revision. */
	const REVISE_LABEL = 'revise';
	/** Whether a Revise sent is still on its way or waiting for the worker: the router refuses a second one meanwhile. */
	const reviseSending = $derived(
		pendingMessages.some(
			(i) => i.label === REVISE_LABEL && (i.state === 'sending' || (i.state === 'stored' && i.outcome.state === 'waiting'))
		)
	);
	/** The planning request as it stood when the last Revise was sent: until it moves on, that Revise is not reflected yet. */
	let planningAtRevise = $state<string | null>(null);
	/** Whether the last Revise sent is on its way, waiting or recorded, and the planning request not yet seen to move on: Approve and Keep wait. */
	const reviseAwaited = $derived.by(() => {
		const last = tracked.filter((i) => i.slot === MESSAGE_SLOT && i.label === REVISE_LABEL).at(-1);
		const live =
			last !== undefined &&
			(last.state === 'sending' ||
				(last.state === 'stored' && (last.outcome.state === 'waiting' || last.outcome.state === 'recorded')));
		return live && planningStamp(page?.side.planning) === planningAtRevise;
	});
	/** The stored commands nothing has decided yet, as a string: the poll restarts only when they change. */
	const undecidedKeys = $derived(page ? outbox.undecided(page.entries).join('\n') : '');
	const doHintText = $derived(page ? doHint(page.task.archived) : undefined);
	const sentCommands = $derived(tracked.filter((i) => i.slot !== MESSAGE_SLOT && !i.slot.startsWith(RELATION_SLOT)));
	/** The relation changes sent, each with how far it got; one the page shows is done. */
	const relationChanges = $derived.by(() => {
		const shown = page?.side.relations;
		const out: ShownChange[] = [];
		for (const item of tracked) {
			const change = changeOf(item);
			if (shown && change) {
				out.push({ item, change, state: changeState(item, change, shown) });
			}
		}
		return out;
	});
	const awaited = $derived(relationChanges.some((c) => c.state === 'accepted'));
	// svelte-ignore state_referenced_locally
	const find = tasks ? taskSearch(tasks.tasks, tasks.task) : undefined;
	/** The tasks a picker's text names, this one left out. */
	const search = find ? (query: string) => find(query, [id]) : undefined;

	let branching = $state<Entry | undefined>();
	/** The branches sent from this page, until the thread holds their command. */
	let sentBranches = $state<SentBranch[]>([]);
	const branches = $derived(branchesOf(page?.entries ?? [], sentBranches));
	const busy = $derived(
		new Set(
			sentCommands
				.filter((i) => i.state === 'sending' || (i.state === 'stored' && i.outcome.state === 'waiting'))
				.map((i) => i.slot)
		)
	);
	/** The auto-merge toggles sent from the page, oldest first: the transcript says, before the task sync, what one set. */
	let autoMergeSends = $state<AutoMergeSend[]>([]);
	const autoMergeDecided = $derived(page ? autoMergeSent(autoMergeSends, page.entries) : -1);
	const autoMerge = $derived(
		autoMergeDecided >= 0 ? autoMergeSends[autoMergeDecided].on : (page?.task.autoMerge ?? false)
	);
	// Once the sync reads into the task what a toggle set, it decides alone: a later pass that changes it changes the button.
	$effect(() => {
		if (autoMergeDecided >= 0 && autoMergeSends[autoMergeDecided].on === (page?.task.autoMerge ?? false)) {
			autoMergeSends = autoMergeSends.slice(autoMergeDecided + 1);
		}
	});
	const applicable = $derived(
		page
			? pageCommands(
					rowCommands(
						page.task.status,
						page.side.pullRequests,
						page.side.runs,
						page.task.archived,
						page.task.deleted,
						autoMerge,
						page.side.relations.subtasks.length > 0
					),
					planNowIfAskLane && askFirstOffered(planProject),
					planningHeldStart(page.task.status, page.side.planning, page.side.runs, page.task.archived),
					sentCommands
				)
			: []
	);
	/** The owner's picks over the plan's choices, made in its panel: sent with either approve (PlanPanel's, the stepper's). */
	let planPicks = $state<RevisionPicks | null>(null);
	const currentPlanPicks = $derived(page?.side.plan ? picksFor(planPicks, page.side.plan.revision) : NO_PICKS);
	/** The plan's revisions the pane's tabs name: the side's, or the latest alone should none be listed. */
	const planRevisions = $derived(
		page ? (page.side.planRevisions.length > 0 ? page.side.planRevisions : page.side.plan ? [page.side.plan] : []) : []
	);
	/** The main pane's view as last settled (plantabs.ts): the owner's choice of tab while the latest revision stays. */
	let paneStored = $state<PaneState | null>(null);
	const pane = $derived(
		page
			? settlePane(paneStored, planRevisions, defaultView(page.side.plan, page.side.planApproval, page.task.archived))
			: { latest: 0, view: THREAD_VIEW }
	);
	$effect(() => {
		// Settle the default once per latest revision, so a decision made in its tab does not take the tab away.
		const settled = pane;
		if (untrack(() => paneStored) !== settled) {
			paneStored = settled;
		}
	});
	/** The plan revision the pane shows, which the stepper's plan actions act on: the latest under the thread tab. */
	const shownPlan = $derived(planRevisions.find((r) => r.revision === shownRevision(pane)) ?? page?.side.plan ?? null);

	function showPane(view: PaneView) {
		paneStored = { latest: pane.latest, view };
	}

	/** Opens a reached Draft or Plan step to read, in the main pane. */
	function openStep(stage: Stage) {
		const view = page && stepView(stage, planRevisions, page.side.planApproval);
		if (view) {
			showPane(view);
		}
	}
	const moveChoices = $derived(
		page ? moveTargets(page.task.status, page.task.archived, page.side.moveProjects, page.side.runs) : []
	);
	/** What the stage stepper reads of the task. */
	const stageFacts = $derived<StageFacts | undefined>(
		page
			? {
					status: page.task.status,
					planning: page.side.planning,
					plan: page.side.plan,
					approval: page.side.planApproval,
					runs: page.side.runs,
					pullRequests: page.side.pullRequests.length,
					waitingFor: firstOpenBlocker(page.side.relations.blockedBy)?.title
				}
			: undefined
	);
	const stage = $derived(stageFacts ? stageOf(stageFacts) : undefined);
	/** Whether the composer's Revise applies: a plan proposed, not yet being revised, and no Revise of it pending. */
	const reviseOffered = $derived(
		!!page &&
			!!commands &&
			!reviseSending &&
			revisable({
				stage,
				mode: page.task.mode,
				archived: page.task.archived,
				plan: page.side.plan,
				approval: page.side.planApproval,
				planning: page.side.planning
			})
	);
	/** The composer's primary verb for the stage: Revise, Send to agent, or none. */
	const verb = $derived(page ? composerVerb(reviseOffered, page.side.messageModes) : undefined);
	const steps = $derived(stageFacts ? stageSteps(stageFacts, clock) : []);
	const liveRun = $derived(page ? liveTaskRun(page.side.runs) !== undefined : false);
	/** A do task at its Draft stage: Plan's reason needs the project's lanes. */
	const draftDo = $derived(stage === 'DRAFT' && page?.task.mode === 'DO');
	const actions = $derived(
		page && stage
			? stageActions({
					stage,
					task: page.task,
					planning: page.side.planning,
					plan: page.side.plan,
					approval: page.side.planApproval,
					shown: shownPlan?.revision,
					commands: applicable,
					askLane: planOptions ? askFirstOffered(planProject) : undefined,
					pullRequests: page.side.pullRequests,
					live: liveRun,
					sent: startRecorded(sentCommands) || planNowRecorded(sentCommands),
					revising: reviseAwaited,
					openBlockers: page.task.openBlockers ?? 0
				})
			: { main: [], more: [] }
	);
	const actionsBusy = $derived(busyActions(actions, busy));
	/** Edit next run: on an open task past its start (Run, Review), a live run's or not, where no Skip to Run opens the settings. */
	const nextRunEditable = $derived(
		!!page && (stage === 'RUN' || stage === 'REVIEW') && resourcesChangeable(page.task.status, page.task.archived)
	);
	const menuCommands = $derived(applicable.filter((c) => TASK_MENU_COMMANDS.includes(c.command)));
	/** Whether the header's relation picker is open. */
	let relating = $state(false);
	/** The run settings panel: confirming a start, or the settings of the next run while one is live; undefined while closed. */
	let settingsFor = $state<'start' | 'next' | undefined>();
	/** The task's settings when the panel opened: the panel starts from them, and only what the owner changed from them is sent, so a change the stream brings meanwhile is not written back. */
	let settingsBefore = $state.raw<RunSettings | undefined>();
	let settingsSending = $state(false);

	/** Opens the run settings panel for a start or the next run, from the task's settings as they stand. */
	function openSettings(purpose: 'start' | 'next') {
		if (page) {
			settingsBefore = taskSettings(page.task, autoMerge);
			settingsFor = purpose;
		}
	}

	function closeSettings() {
		settingsFor = undefined;
		settingsBefore = undefined;
	}
	const settingsOptions = $derived<RunSettingsOptions | undefined>(
		page
			? {
					kinds: kindOptions(page.side.opsTargets),
					agents: page.side.agents,
					efforts: (agent: string) => effortsOf(planProject, agent),
					cores: page.side.coreChoices,
					memory: page.side.memoryChoices,
					accounts: page.side.accountChoices,
					locked: taskLocks(page.task.mode, liveRun)
				}
			: undefined
	);
	const progress = $derived.by(() => {
		const entries = page?.entries ?? [];
		const out = new Map<string, Progress>();
		for (const e of entries) {
			const p = sentThroughGordon(e) ? progressOf(e, entries) : undefined;
			if (p) {
				out.set(e.id, p);
			}
		}
		return out;
	});

	function sendMessage(api: CommandsApi, action: ComposerAction, text: string) {
		if (action === 'REVISE') {
			// The planning request it opens is read again, so Revise gives way to the revision awaited.
			planningAtRevise = planningStamp(page?.side.planning);
			void outbox
				.send(MESSAGE_SLOT, REVISE_LABEL, text, (key) => api.planNow(id, key, text))
				.then((stored) => {
					if (stored && page) {
						void refreshSide(page);
					}
				});
			return;
		}
		const mode = action;
		void outbox.send(MESSAGE_SLOT, MODE_LABELS[mode], text, (key) => api.sendMessage(id, key, mode, text));
	}

	function sendCommand(api: CommandsApi, spec: RowCommandSpec): Promise<boolean> {
		return outbox.send(spec.command, spec.sent ?? spec.label, '', (key) => {
			const toggle = spec.command === MERGE_WHEN_GREEN || spec.command === CANCEL_MERGE_WHEN_GREEN;
			if (toggle && !autoMergeSends.some((s) => s.key === key)) {
				autoMergeSends = [...autoMergeSends, { key, on: spec.command === MERGE_WHEN_GREEN }];
			}
			return spec.command === PLAN_NOW_SLOT ? api.planNow(id, key, null) : api.command(spec.command, id, key);
		});
	}

	function setAgent(api: CommandsApi, agent: string): Promise<boolean> {
		return outbox.send(AGENT_SLOT, `Agent: ${agent}`, '', (key) => api.setAgent(id, key, agent));
	}

	/** Writes the edited description and shows what the API stored; a failure is the editor's to show. */
	async function saveDescription(api: DescriptionsApi, text: string) {
		const edited = await api.edit(id, text);
		localWrites++;
		if (page) {
			page.setSide({ ...page.side, ...edited });
		}
	}

	function setResources(api: CommandsApi, choice: ResourceChoice): Promise<boolean> {
		return outbox.send(RESOURCES_SLOT, resourcesLabel(choice), '', (key) => api.setResources(id, key, choice));
	}

	function setAccount(api: CommandsApi, account: string): Promise<boolean> {
		return outbox.send(ACCOUNT_SLOT, accountChangeLabel(account), '', (key) => api.setAccount(id, key, account));
	}

	function setMode(api: CommandsApi, choice: Pick<ModeChoice, 'label' | 'mode' | 'opsTarget'>): Promise<boolean> {
		return outbox.send(MODE_SLOT, `Mode: ${choice.label}`, '', (key) => api.setMode(id, key, choice.mode, choice.opsTarget));
	}

	/** The auto-merge toggle's command: on, or off. */
	function autoMergeSpec(on: boolean): RowCommandSpec {
		const spec = ROW_COMMANDS.find((c) => c.command === MERGE_WHEN_GREEN) as RowCommandSpec;
		return on ? spec : { ...spec, ...AUTO_MERGE_ON };
	}

	/** Sends the run settings the panel changed, then, for a start, the start itself: none once a setting was not stored, which the commands sent list shows. */
	async function applySettings(api: CommandsApi, before: RunSettings, after: RunSettings, start: boolean) {
		if (!page) {
			return;
		}
		settingsSending = true;
		try {
			const stored = await sendSettings(before, after, kindOptions(page.side.opsTargets), {
				kind: (k) => setMode(api, k),
				agent: (a) => setAgent(api, a),
				resources: (cores, memory) => setResources(api, { cores, memory }),
				account: (a) => setAccount(api, a),
				autoMerge: (on) => sendCommand(api, autoMergeSpec(on))
			});
			if (start && stored) {
				const spec = ROW_COMMANDS.find((c) => c.command === START_SLOT) as RowCommandSpec;
				followNextRun();
				if (!(await sendCommand(api, spec))) {
					followFrom = null;
				}
			}
		} finally {
			settingsSending = false;
			closeSettings();
		}
	}

	/** Approves the revision shown with the picks made on it; a one-task plan's approval follows the run it starts, until the approval ends without one. */
	function approve(api: CommandsApi, plan: PlanRevision) {
		const follow = plan.shape === 'TASK';
		if (follow) {
			followNextRun(true);
		}
		// A start from the run settings meanwhile replaces this follow: it is not this approval's to end.
		const mine = followFrom;
		void outbox
			.send(APPROVE_PLAN_SLOT, `Approve plan v${plan.revision}`, '', (key) =>
				api.approvePlan(id, key, plan.revision, planApprovalChoices(plan, picksFor(planPicks, plan.revision)))
			)
			.then((sent) => {
				if (follow && !sent && followFrom === mine) {
					followFrom = null;
				}
			});
	}

	/** Does what a stepper action says: sends its command, or opens the run settings or the live run. */
	function stageAction(api: CommandsApi, action: StageAction) {
		const plan = shownPlan;
		switch (action.kind) {
			case 'plan':
				void sendCommand(api, PLAN_NOW_COMMAND);
				return;
			case 'skipToRun':
			case 'runWithoutPlan':
				openSettings('start');
				return;
			case 'approve':
				if (plan) {
					approve(api, plan);
				}
				return;
			case 'keepPlan':
				if (plan) {
					void outbox.send(KEEP_PLAN_SLOT, 'Keep plan for later', '', (key) => api.keepPlan(id, key, plan.revision));
				}
				return;
			case 'compare':
				if (plan) {
					showPane({ kind: 'compare', revision: plan.revision });
				}
				return;
			case 'discardPlan':
				void outbox.send(DISCARD_PLAN_SLOT, 'Discard plan', '', (key) => api.cancelPlanning(id, key));
				return;
			case 'liveLog': {
				const key = lastRunKey(items);
				if (key !== undefined) {
					void scrollToItem(key);
				}
				return;
			}
			case 'stopRun':
			case 'command':
				if (action.command) {
					void sendCommand(api, action.command);
				}
				return;
		}
	}

	function moveTask(api: CommandsApi, project: string) {
		void outbox.send(MOVE_SLOT, `Move to ${project}`, '', (key) => api.moveTask(id, key, project));
	}

	function retract(api: CommandsApi, messageId: string) {
		if (!busy.has(RETRACT_SLOT + messageId)) {
			void outbox.send(RETRACT_SLOT + messageId, 'Retract', '', (key) => api.retract(id, key, messageId));
		}
	}

	function setRelation(api: RelationsApi, change: RelationChange) {
		const slot = relationSlot(change.kind, change.other);
		const same = relationChanges.filter((c) => c.item.slot === slot);
		if (same.some((c) => undecided(c.state))) {
			return;
		}
		// The relation's earlier changes are decided: this one takes their place.
		for (const c of same) {
			outbox.dismiss(c.item.key);
		}
		void outbox.send(slot, changeLabel(change), '', (key) => api.set(id, key, change.kind, change.other, change.remove), change);
	}

	function relationIssue(kind: EditKind, task: RelationTask): string | undefined {
		return page ? relationProblem(id, page.side.relations, kind, task.id) : undefined;
	}

	// Asks what became of each stored command the transcript holds nothing
	// of yet: one with no entry (dead-lettered, or on a task no configured
	// project holds) is answered only by its stored row.
	$effect(() => {
		const api = commands;
		if (!api || undecidedKeys === '') {
			return;
		}
		return pollStored(outbox, undecidedKeys.split('\n'), (key) => api.outcome(id, key), outcomePollMs);
	});

	// A command done fades as the notice of a created task does; one not
	// sent, refused, failed or unanswered fades later (commandFadeMs): the
	// row has no Dismiss. Once one is decided, the
	// page reads the task again: the answer may come from its stored row
	// before the stream brings the task's new status.
	const readAfter = new Set<string>();
	$effect(() => {
		for (const c of sentCommands) {
			const ms = commandFadeMs(c, CREATED_NOTICE_MS);
			if (ms !== undefined) {
				outbox.fade(c.key, ms);
			}
			if (page && commandDecided(c.outcome) && !readAfter.has(c.key)) {
				readAfter.add(c.key);
				void refreshSide(page);
			}
		}
	});
	$effect(() => () => outbox.stopFading());

	// A change the page now shows is done: its line goes.
	$effect(() => {
		for (const c of relationChanges) {
			if (c.state === 'shown') {
				outbox.dismiss(c.item.key);
			}
		}
	});

	// An accepted relation shows once the task sync read it back: read the
	// surroundings again until it does, for RELATION_POLL_LIMIT_MS at most.
	$effect(() => {
		const s = page;
		if (!awaited || !s) {
			return;
		}
		const until = Date.now() + RELATION_POLL_LIMIT_MS;
		const timer = setInterval(() => {
			if (Date.now() > until) {
				clearInterval(timer);
			} else if (document.visibilityState !== 'hidden') {
				void refreshSide(s);
			}
		}, relationPollMs);
		return () => clearInterval(timer);
	});

	// A run waiting for its output names its pod once it has one: read the
	// runs again until every waiting run's is named, for podPollLimitMs at most.
	$effect(() => {
		const s = page;
		if (!podAwaited || !s) {
			return;
		}
		const until = Date.now() + podPollLimitMs;
		const timer = setInterval(() => {
			if (Date.now() > until) {
				clearInterval(timer);
			} else if (document.visibilityState !== 'hidden') {
				void refreshSide(s);
			}
		}, podPollMs);
		return () => clearInterval(timer);
	});

	function message(e: unknown): string {
		return e instanceof Error ? e.message : String(e);
	}

	function connect(s: ThreadState) {
		closeStream?.();
		closeStream = openTaskStream(
			id,
			() => s.cursor(),
			{
				task: (task) => {
					const before = s.task.status;
					s.setTask(task);
					if (task.status !== before) {
						void refreshSide(s);
					}
				},
				entry: (entry) => {
					if (s.addEntry(entry)) {
						void refreshSide(s);
					}
				},
				run: (header) => s.setRunHeader(header),
				runEvent: (msg) => s.addRunEvent(msg),
				draft: (d) => s.setDraft(d),
				// A plan's later revision moves neither the status nor the thread.
				plan: () => void refreshSide(s),
				gone: () => (missing = true),
				status: (status) => (streamStatus = status)
			},
			openSource,
			probeStream
		);
	}

	/** Shows the snooze, priority or tags a write answered. */
	function written(state: SnoozeState | PriorityState | TagsState | TitleState) {
		localWrites++;
		page?.setTask({ ...page.task, ...state });
	}

	/** Reads what surrounds the thread again; a read asked for during one runs once after it. */
	async function refreshSide(s: ThreadState) {
		if (sideReading) {
			sideAgain = true;
			return;
		}
		sideReading = true;
		try {
			do {
				sideAgain = false;
				const writes = localWrites;
				const side = await loadSide(id);
				if (side === null) {
					missing = true;
					return;
				}
				if (writes !== localWrites) {
					sideAgain = true;
					continue;
				}
				s.setSide(side);
			} while (sideAgain);
		} catch (e) {
			error = message(e);
		} finally {
			sideReading = false;
		}
	}

	/** Reads the stored events of an ended run the page does not hold, page by page. */
	async function readRun(uid: string) {
		const s = page;
		if (!s || !s.incomplete(uid) || loadingRuns.has(uid)) {
			return;
		}
		loadingRuns.add(uid);
		try {
			let page: RunEventPage;
			do {
				page = await loadEvents(uid, s.position(uid));
				s.addRunEvents(uid, page.events);
			} while (page.next !== null && page.events.length > 0);
			const { [uid]: _, ...rest } = runErrors;
			runErrors = rest;
		} catch (e) {
			runErrors = { ...runErrors, [uid]: message(e) };
		} finally {
			loadingRuns.delete(uid);
		}
	}

	/** The thread's box: a chat's page opens scrolled to its end. */
	let threadBox = $state<HTMLElement>();

	/** Scrolls a chat to its end once its thread is drawn. */
	async function toChatEnd() {
		await tick();
		threadBox?.scrollIntoView({ block: 'end' });
	}

	/** The thread's list of items, for scrolling one into view. */
	let entriesList = $state<HTMLElement>();
	/** The run blocks the thread held when the owner approved and started a one-task plan; null while not following. */
	let followFrom = $state.raw<Set<string> | null>(null);

	/** Whether the follow under way is an approval's: it ends once the approval does without a run (approvalEnded). */
	let followingApproval = $state(false);

	/** Follows the run the owner just started (by approving a one-task plan, when approval): the first new run block is scrolled into view. */
	function followNextRun(approval = false) {
		followFrom = runKeys(items);
		followingApproval = approval;
	}

	// An approval Gordon refused, failed or never answered starts no run to follow.
	$effect(() => {
		if (!followFrom || !followingApproval) {
			return;
		}
		const sent = tracked.filter((i) => i.slot === APPROVE_PLAN_SLOT).at(-1);
		if (sent?.state === 'stored' && approvalEnded(sent.outcome)) {
			followFrom = null;
		}
	});

	$effect(() => {
		const from = followFrom;
		if (!from) {
			return;
		}
		const key = firstNewRun(items, from);
		if (key !== undefined) {
			followFrom = null;
			void scrollToItem(key);
		}
	});

	/** Scrolls the thread's item under key into view once it is drawn, opening the Thread tab first. */
	async function scrollToItem(key: string) {
		untrack(() => pane.view.kind !== 'thread' && showPane(THREAD_VIEW));
		await tick();
		const li = [...(entriesList?.children ?? [])].find((el) => el instanceof HTMLElement && el.dataset.item === key);
		li?.scrollIntoView({ block: 'start' });
	}

	onMount(() => {
		let stopped = false;
		load(id)
			.then((thread) => {
				if (stopped) {
					return;
				}
				if (thread === null) {
					missing = true;
					return;
				}
				const s = new ThreadState(thread, defer);
				page = s;
				if (isChat(thread.task)) {
					void toChatEnd();
				}
				if (!isGlobalChat(thread.task)) {
					onproject?.(thread.task.project);
				}
				connect(s);
			})
			.catch((e: unknown) => {
				error = message(e);
			});
		return () => {
			stopped = true;
			closeStream?.();
			document.title = APP_TITLE;
		};
	});

	onMount(() => {
		const tick = setInterval(() => (clock = now()), clockMs);
		return () => clearInterval(tick);
	});

	onMount(() => chatReads?.attach());

	// A chat's answers are read once its page shows them.
	$effect(() => {
		if (chatReads && page && chat) {
			chatReads.seen(page.task.id, page.entries);
		}
	});

	$effect(() => {
		document.title = page ? `${chatTitle(page.task) ?? page.task.title} · ${APP_TITLE}` : APP_TITLE;
	});
</script>

{#snippet stagePanel()}
	{#if page}
		<StageStepper
			{steps}
			actions={commands ? actions : { main: [], more: [] }}
			busy={actionsBusy}
			onaction={(action) => commands && stageAction(commands, action)}
			onstep={openStep}
		/>
		{#if commands && nextRunEditable && !settingsFor}
			<button type="button" class="link-button" onclick={() => openSettings('next')}>Edit next run</button>
		{/if}
		{#if commands && settingsFor && settingsBefore && settingsOptions}
			{@const api = commands}
			{@const before = settingsBefore}
			{@const start = settingsFor === 'start'}
			<RunSettingsPanel
				title={start ? 'Run settings' : 'Next run settings'}
				note={start || !liveRun ? undefined : 'The live run keeps what it started with: these apply from the next run.'}
				options={settingsOptions}
				initial={before}
				submitLabel={start ? 'Start' : 'Save for next run'}
				busy={settingsSending}
				onsubmit={(after) => void applySettings(api, before, after, start)}
				oncancel={closeSettings}
			/>
		{/if}
	{/if}
{/snippet}

{#if missing}
	<section class="surface">
		<h2>No such task</h2>
		<p>Task {id} does not exist (or no longer does). <a href="/">Back to the inbox</a></p>
	</section>
{:else if page}
	<div class="page">
		<section class="surface thread" bind:this={threadBox}>
			{#if globalChatPage}
				<GlobalChatHeader api={globalChat} pollMs={switchPollMs} restart={restartChat} {newKey} />
			{:else if chat}
				<ProjectChatHeader project={page.task.project} api={projectChats} restart={restartChat} {newKey} />
				<!-- Tasks its asks filed as proposals before create_task filed backlog tasks wait for the owner's go here. -->
				<TaskProposals
					{id}
					ownProposal={null}
					closed={false}
					archived={page.task.archived}
					agentSubtasks={page.side.agentSubtasks}
					{decide}
					outcome={commands?.outcome}
					{newKey}
					ondecided={() => page && void refreshSide(page)}
					pollMs={relationPollMs}
				/>
			{:else}
			<TaskTabs {id} current="thread" />
			<TaskHeader
				task={page.task}
				relations={page.side.relations}
				pullRequests={page.side.pullRequests}
				builds={page.side.builds}
				coreChoices={page.side.coreChoices}
				memoryChoices={page.side.memoryChoices}
				{snooze}
				onsnooze={written}
				{priority}
				onpriority={written}
				{tags}
				ontags={written}
				title={titles}
				ontitle={written}
				now={clock}
				bind:relating
				edits={relations && search
					? {
							changes: relationChanges.filter((c) => c.state !== 'shown'),
							search,
							onset: (change) => relations && setRelation(relations, change),
							onretry: (key) => void outbox.retry(key),
							ondismiss: (key) => outbox.dismiss(key)
						}
					: undefined}
			>
				{#snippet menu()}
					{#if commands}
						{@const api = commands}
						<TaskMenu
							projects={moveChoices}
							commands={menuCommands}
							onrelate={relations && search ? () => (relating = true) : undefined}
							{busy}
							onmove={(project) => moveTask(api, project)}
							onsend={(spec) => void sendCommand(api, spec)}
						/>
					{/if}
				{/snippet}
				{#snippet stage()}
					{@render stagePanel()}
				{/snippet}
			</TaskHeader>
			<TaskDescription
				description={page.side.description}
				format={page.side.descriptionFormat}
				attachments={page.side.attachments}
				onsave={descriptions &&
				!page.task.archived &&
				descriptionEditable(page.task.status, page.side.planning !== null || page.side.plan !== null)
					? (text) => saveDescription(descriptions, text)
					: undefined}
				archived={page.task.archived}
				paste={pasteTarget}
			/>
			<PlanningPanel
				{id}
				archived={page.task.archived}
				planning={page.side.planning}
				cancelPlanning={commands?.cancelPlanning}
				retry={commands ? (i, key) => commands.planNow(i, key, null) : undefined}
				startTask={commands ? (i, key) => commands.command('startTask', i, key) : undefined}
				outcome={commands ? (key) => commands.outcome(id, key) : undefined}
				{newKey}
				ondecided={() => page && void refreshSide(page)}
				pollMs={relationPollMs}
			/>
			<PlanPane
				revisions={planRevisions}
				approval={page.side.planApproval}
				view={pane.view}
				onview={showPane}
				coreChoices={page.side.coreChoices}
				memoryChoices={page.side.memoryChoices}
				project={planProject}
			>
				{#snippet latest()}
					{#if page}
					<PlanPanel
						status={page.task.status}
						openBlockers={page.task.openBlockers ?? 0}
						archived={page.task.archived}
						plan={page.side.plan}
						approval={page.side.planApproval}
						planning={page.side.planning}
						coreChoices={page.side.coreChoices}
						memoryChoices={page.side.memoryChoices}
						project={planProject}
						inherited={{
							agent: page.task.agent,
							effort: page.task.effort,
							cores: page.task.cores ?? null,
							memory: page.task.memory ?? null
						}}
						picks={currentPlanPicks}
						onpick={(choices) => page?.side.plan && (planPicks = { revision: page.side.plan.revision, choices })}
					/>
					{/if}
				{/snippet}
			</PlanPane>
			{#if pane.view.kind === 'draft'}
				<DraftView
					draft={draftOf(
						{ title: page.task.title, description: page.side.description, format: page.side.descriptionFormat },
						page.side.planApproval
					)}
					attachments={page.side.attachments}
					onclose={() => showPane(THREAD_VIEW)}
				/>
			{/if}
			<TaskProposals
				{id}
				ownProposal={page.side.ownProposal}
				closed={page.task.status === 'DONE' || page.task.status === 'WONT_DO'}
				archived={page.task.archived}
				planPending={planAwaitsDecision(page.side.plan, page.side.planApproval)}
				agentSubtasks={page.side.agentSubtasks}
				{decide}
				outcome={commands?.outcome}
				{newKey}
				ondecided={() => page && void refreshSide(page)}
				pollMs={relationPollMs}
				coreChoices={page.side.coreChoices}
				memoryChoices={page.side.memoryChoices}
				setResources={commands?.setResources}
				agents={page.side.agents}
				setAgent={commands?.setAgent}
			/>
			{/if}
			{#if error}
				<p class="error" role="alert">Could not read the task: {error}</p>
			{/if}
			{#if streamStatus === 'reconnecting'}
				<p class="notice" role="status">Live updates interrupted: reconnecting…</p>
			{:else if streamStatus === 'disconnected'}
				<p class="notice" role="status">
					Live updates disconnected: retrying…
					<button type="button" onclick={() => page && connect(page)}>Reconnect now</button>
				</p>
			{:else if streamStatus === 'closed'}
				<p class="notice" role="status">
					Live updates stopped.
					<button type="button" onclick={() => page && connect(page)}>Reconnect</button>
				</p>
			{/if}
			{#if page.truncated}
				<p class="notice" role="note">The transcript is longer than this page reads: its oldest entries are shown.</p>
			{/if}
			<div class="thread-pane" hidden={pane.view.kind !== 'thread'}>
			<label class="filter">
				<input
					type="checkbox"
					checked={!hidePRNotices}
					onchange={(e) => setHidePRNotices(!e.currentTarget.checked)}
				/>
				Show pull request notices
			</label>
			<ol class="entries" aria-label="Thread" bind:this={entriesList}>
				{#each shownItems(items, hidePRNotices) as item (itemKey(item))}
					<li data-item={itemKey(item)}>
						{#if item.kind === 'entry'}
							<ThreadEntry
								entry={item.entry}
								now={clock}
								progress={progress.get(item.entry.id)}
								onretract={commands ? (m) => commands && retract(commands, m) : undefined}
								branches={branches.get(item.entry.id)}
								onbranch={tasks ? () => (branching = item.entry) : undefined}
								branchNew={chat}
								{images}
							/>
						{:else if item.kind === 'waiting'}
							<WaitingRun run={item.run} pod={item.pod} />
						{:else}
							{@const view = page.runs.get(item.uid)}
							{#if view}
								<RunBlock {view} onopen={readRun} />
								{#if runErrors[item.uid]}
									<p class="error" role="alert">Could not read the run's output: {runErrors[item.uid]}</p>
								{/if}
							{/if}
						{/if}
					</li>
				{:else}
					{#if page.drafts.length === 0}
						<li class="empty">Nothing in the thread yet.</li>
					{/if}
				{/each}
				{#each page.drafts as d (d.key)}
					<li><ThreadEntry entry={draftEntry(d)} now={clock} streaming {images} /></li>
				{/each}
			</ol>
			</div>
			{#if commands}
				{@const api = commands}
				<ReplyBox
					project={page.task.project}
					modes={page.side.messageModes}
					pending={pendingMessages}
					doHint={doHintText}
					verb={chat ? undefined : verb}
					reviseHint={page.side.plan ? reviseHint(page.task.project, page.side.plan.revision) : undefined}
					offNote={globalChatPage ? GLOBAL_CHAT_OFF : chat ? PROJECT_CHAT_OFF : undefined}
					choose={!chat}
					autofocus={chat}
					paste={chat ? undefined : pasteTarget}
					onsend={(mode, text) => sendMessage(api, mode, text)}
					onretry={(key) => void outbox.retry(key)}
					ondiscard={(key) => outbox.dismiss(key)}
					relate={relations && search && !chat
						? {
								search,
								problem: relationIssue,
								onrelate: (kind, t) =>
									relations && setRelation(relations, { kind, other: t.id, title: t.title, remove: false })
							}
						: undefined}
				/>
				{#if !chat}
					<!-- The stepper and the Task menu send the commands: this lists what became of each. -->
					<CommandRow commands={[]} sent={sentCommands} {busy} onsend={(spec) => void sendCommand(api, spec)} onretry={(key) => void outbox.retry(key)} />
				{/if}
			{/if}
		</section>
		{#if tasks && branching}
			{@const from = branching}
			<BranchDialog
				api={tasks}
				task={page.task}
				entry={from}
				{newKey}
				onbranched={(stored) => {
					if (stored.branch) {
						sentBranches = [...sentBranches, { entry: from.id, key: branchKey(stored.project, stored.key), title: stored.title }];
					}
				}}
				onclose={() => (branching = undefined)}
			/>
		{/if}
		<TaskSidebar
			id={page.task.id}
			attachments={page.side.attachments}
			{attach}
			archived={page.task.archived}
			onattached={() => page && refreshSide(page)}
			runs={page.side.runs}
			now={clock}
			subtasks={page.side.relations.subtasks}
			siblings={page.side.siblings}
			attachmentsOnly={chat}
		/>
	</div>
{:else if error}
	<p class="error" role="alert">Could not read the task: {error}</p>
{:else}
	<p class="loading">Reading the task…</p>
{/if}

<style>
	.page {
		display: grid;
		grid-template-columns: minmax(0, 1fr) 18rem;
		gap: var(--space-6);
		align-items: start;
		max-width: var(--page-wide);
	}
	@media (max-width: 60rem) {
		.page {
			grid-template-columns: minmax(0, 1fr);
		}
	}
	.thread {
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
		min-width: 0;
	}
	.entries {
		list-style: none;
		margin: 0;
		padding: var(--space-4) 0 0;
		border-top: 1px solid var(--color-border);
		display: flex;
		flex-direction: column;
		gap: var(--space-4);
	}
	.link-button {
		align-self: flex-start;
		padding: 0;
		border: 0;
		background: none;
		color: var(--color-link);
		text-decoration: underline;
		font-size: var(--font-size-sm);
	}
	.filter {
		display: flex;
		align-items: center;
		gap: var(--space-2);
		align-self: flex-end;
		color: var(--color-muted);
	}
	.empty,
	.loading {
		color: var(--color-muted);
	}
	.notice {
		margin: 0;
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
		color: var(--color-warning);
		background: var(--color-warning-bg);
	}
	.error {
		margin: 0;
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
</style>
