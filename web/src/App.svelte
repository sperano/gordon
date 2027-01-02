<script lang="ts">
	import AccountLimitsBar from './lib/AccountLimitsBar.svelte';
	import BoardPage from './lib/BoardPage.svelte';
	import BuildsPage from './lib/BuildsPage.svelte';
	import CostPage from './lib/CostPage.svelte';
	import ChatPage from './lib/ChatPage.svelte';
	import HelpPage from './lib/HelpPage.svelte';
	import HistoryPage from './lib/HistoryPage.svelte';
	import InboxPage from './lib/InboxPage.svelte';
	import ListPage from './lib/ListPage.svelte';
	import NewTaskDialog from './lib/NewTaskDialog.svelte';
	import NewProjectPage from './lib/NewProjectPage.svelte';
	import NotificationBell from './lib/NotificationBell.svelte';
	import NewTaskPanel from './lib/NewTaskPanel.svelte';
	import PaletteSelect from './lib/PaletteSelect.svelte';
	import ParentPage from './lib/ParentPage.svelte';
	import PodsPage from './lib/PodsPage.svelte';
	import ProjectMasthead from './lib/ProjectMasthead.svelte';
	import SearchPage from './lib/SearchPage.svelte';
	import SettingsPage from './lib/SettingsPage.svelte';
	import SidebarProjects from './lib/SidebarProjects.svelte';
	import TaskPage from './lib/TaskPage.svelte';
	import ThemeToggle from './lib/ThemeToggle.svelte';
	import type { Fetch } from './lib/api';
	import { loadBoard, markProject, sendCommand } from './lib/board';
	import { cancelAndWatch, loadBuildsAvailable as readBuildsAvailable } from './lib/builds';
	import { buildTarget } from './lib/buildsview';
	import { loadBuildOutput } from './lib/buildoutput';
	import { openBuildsStream, type OpenBuildsStream } from './lib/buildsstream';
	import { commandsApi } from './lib/commands';
	import { descriptionsApi } from './lib/description';
	import { titleApi } from './lib/title';
	import { attachApi } from './lib/attachments';
	import { avatarURL } from './lib/avatar';
	import { loadCost } from './lib/cost';
	import { CHAT_HREF, globalChatApi } from './lib/globalchat';
	import { chatHref, projectChatApi } from './lib/projectchat';
	import { isShortcut } from './lib/dialog';
	import { loadInbox, taskHref, type Inbox } from './lib/inbox';
	import { markChatReadApi } from './lib/chatreads';
	import { loadLimits as readLimits, type HeaderLimits } from './lib/limits';
	import { newProjectApi } from './lib/newproject';
	import { newTaskApi } from './lib/newtask';
	import { browserAlerts, notificationsApi, type Alerts, type NotificationsApi } from './lib/notifications';
	import { browserPush, pushApi, type PushApi, type PushDevice } from './lib/webpush';
	import { loadParent } from './lib/parent';
	import { loadPods as readPods, loadPodsStatus as readPodsStatus, PODS_HREF, type Pods, type PodsStatus } from './lib/pods';
	import { relationsApi } from './lib/relations';
	import { patternOf, routeOf } from './lib/route';
	import { recordPageView as sendPageView } from './lib/pageviews';
	import {
		BOARD_HREF,
		BOARD_KEY,
		BUILDS_HREF,
		BUILDS_KEY,
		BUILDS_SHORTCUT,
		CHAT_KEY,
		HELP_HREF,
		HELP_KEY,
		INBOX_HREF,
		INBOX_KEY,
		NEW_TASK_KEY,
		PODS_KEY,
		SEARCH_KEY
	} from './lib/shortcuts';
	import { queryOf, searchTasks, SEARCH_PATH } from './lib/search';
	import { priorityApi } from './lib/priority';
	import { tagsApi } from './lib/tags';
	import { projectRailColor } from './lib/projectchrome';
	import { snoozeApi } from './lib/snooze';
	import { settingsApi, settingsHref } from './lib/settings';
	import { boardProject, loadProjects as readProjects } from './lib/sidebar';
	import { loadHideArchived, saveHideArchived } from './lib/sidebarprefs';
	import { localStore } from './lib/theme';
	import { tokensApi } from './lib/apitokens';
	import { sendDecision } from './lib/subtasks';
	import type { OpenSource } from './lib/taskstream';
	import { loadRunEvents, loadSide, loadThread } from './lib/thread';

	interface Props {
		/** The path the page shows (location.pathname). */
		pathname?: string;
		/** The address's search part (location.search): the search page's query. */
		search?: string;
		/** The page's fragment (location.hash): the builds page's target build, the settings page's section. */
		hash?: string;
		/** Reads the inbox (the web API through fetch). */
		load?: () => Promise<Inbox>;
		/** Reads the accounts' and GitHub's limits the header shows (the web API through fetch). */
		loadLimits?: () => Promise<HeaderLimits>;
		/** Reads the projects the navigation lists (the web API through fetch). */
		loadProjects?: () => Promise<import('./lib/board').ProjectEntry[]>;
		now?: () => number;
		/** The web API's transport, for the thread page. */
		fetchFn?: Fetch;
		/** Opens a task's event stream (an EventSource by default). */
		openSource?: OpenSource;
		/** A fresh idempotency key for each board drop and each new task. */
		newKey?: () => string;
		/** Reads whether the builds answer (a failed read hides their link). */
		loadBuildsAvailable?: () => Promise<boolean>;
		/** Reads the projects that have a chat (an ask Session): the masthead links theirs and c opens it (the chat page's read by default). */
		loadChatProjects?: () => Promise<string[]>;
		/** Opens the builds subscription (through fetchFn by default). */
		subscribeBuilds?: OpenBuildsStream;
		/** Reads whether the pods page is on (OFF hides its link). */
		loadPodsStatus?: () => Promise<PodsStatus>;
		/** Reads the pods (through fetchFn by default). */
		loadPods?: () => Promise<Pods>;
		/** Loads another page (location.assign by default). */
		go?: (href: string) => void;
		/** Reads and marks the owner's notifications (the web API through fetch). */
		notifications?: NotificationsApi;
		/** Desktop alerts (the browser's Notification API by default). */
		alerts?: Alerts;
		/** Web Push to this device (the web API and the browser's PushManager by default). */
		push?: { api: PushApi; device: PushDevice };
		/** Puts an address in place of the page's without loading it (history.replaceState by default). */
		replaceURL?: (href: string) => void;
		/** Where the owner's sidebar choices are kept (localStorage). */
		store?: Storage;
		/** Counts a view of a page by its route pattern (the web API through fetch). */
		recordPageView?: (pattern: string) => void;
	}

	let {
		pathname = window.location.pathname,
		search = window.location.search,
		hash = window.location.hash,
		load = () => loadInbox((input, init) => fetch(input, init)),
		loadLimits = () => readLimits((input, init) => fetch(input, init)),
		loadProjects = () => readProjects((input, init) => fetch(input, init)),
		now = Date.now,
		fetchFn = (input, init) => fetch(input, init),
		openSource,
		newKey,
		loadBuildsAvailable = () => readBuildsAvailable((input, init) => fetch(input, init)),
		subscribeBuilds,
		loadChatProjects,
		loadPodsStatus = () => readPodsStatus((input, init) => fetch(input, init)),
		loadPods,
		go = (href) => window.location.assign(href),
		notifications = notificationsApi((input, init) => fetch(input, init)),
		alerts = browserAlerts,
		push = { api: pushApi((input, init) => fetch(input, init)), device: browserPush },
		replaceURL = (href) => window.history.replaceState(null, '', href),
		store = localStore(),
		recordPageView = (pattern) => void sendPageView((input, init) => fetch(input, init), pattern)
	}: Props = $props();

	/** Whether the sidebar hides the archived projects: read once, kept on each change. */
	// svelte-ignore state_referenced_locally
	let hideArchived = $state(loadHideArchived(store));
	function setHideArchived(hide: boolean) {
		hideArchived = hide;
		saveHideArchived(store, hide);
	}

	/** The page's fragment: the hash prop at first, then the address's on each same-page change (a build id link). */
	// svelte-ignore state_referenced_locally
	let fragment = $state(hash);
	const followHash = () => (fragment = window.location.hash);

	/** Whether the builds page has its link: hidden until the builds are read. */
	let buildsOn = $state(false);
	$effect(() => {
		loadBuildsAvailable().then(
			(available) => (buildsOn = available),
			() => (buildsOn = false)
		);
	});
	const builds = $derived(subscribeBuilds ?? ((handlers) => openBuildsStream(fetchFn, handlers)));

	/** Whether the pods page has its link: hidden until the API says the pods are on. */
	let podsOn = $state(false);
	$effect(() => {
		loadPodsStatus().then(
			(status) => (podsOn = status !== 'OFF'),
			() => (podsOn = false)
		);
	});
	const pods = $derived(loadPods ?? (() => readPods(fetchFn)));

	const route = $derived(routeOf(pathname));
	/** Each page the app opens counts one view of its route pattern; a
	 * path with no page counts none. */
	$effect(() => {
		const pattern = patternOf(route);
		if (pattern !== null) {
			recordPageView(pattern);
		}
	});
	const headings = {
		inbox: 'Inbox',
		task: 'Task',
		graph: 'Subtasks',
		history: 'History',
		cost: 'Cost',
		vikunja: 'Task',
		board: 'Board',
		list: 'List',
		new: 'New task',
		settings: 'Settings',
		'new-project': 'New project',
		builds: 'Builds',
		pods: 'Pods',
		search: 'Search',
		help: 'Help',
		chat: 'Global chat',
		'not-found': 'Not found'
	} as const;
	/** A project chat's heading, beside its project's name in the masthead. */
	const PROJECT_CHAT_HEADING = 'Chat';
	const heading = $derived(
		route.page === 'board' || route.page === 'list'
			? route.project === null
				? `All projects / ${headings[route.page]}`
				: headings[route.page]
				: route.page === 'task'
					? `${headings.task} ${route.id}`
					: route.page === 'chat' && route.project !== null
						? PROJECT_CHAT_HEADING
						: headings[route.page]
	);

	const tasks = $derived(newTaskApi(fetchFn));
	const commands = $derived(commandsApi(fetchFn));
	const descriptions = $derived(descriptionsApi(fetchFn));
	const settings = $derived(settingsApi(fetchFn));
	const tokens = $derived(tokensApi(fetchFn));
	const projects = $derived(newProjectApi(fetchFn));
	const relations = $derived(relationsApi(fetchFn));
	const attach = $derived(attachApi(fetchFn));
	const snooze = $derived(snoozeApi(fetchFn));
	const priority = $derived(priorityApi(fetchFn));
	const tags = $derived(tagsApi(fetchFn));
	const titles = $derived(titleApi(fetchFn));
	const globalChat = $derived(globalChatApi(fetchFn));
	const projectChats = $derived(projectChatApi(fetchFn));
	const markChatRead = $derived(markChatReadApi(fetchFn));
	let adding = $state(false);
	/** Project colors saved since the sidebar made its one page-load read. */
	let projectColors = $state<ReadonlyMap<string, string>>(new Map());
	/** The sidebar's one page-load project read, shared with the masthead. */
	let projectEntries = $state<import('./lib/board').ProjectEntry[]>([]);
	/** A task-family or settings page reports its project after its own read. */
	let loadedProject = $state<string | null>(null);
	const routeProject = $derived(
		route.page === 'board' || route.page === 'list' || route.page === 'settings' || route.page === 'chat'
			? route.project
			: null
	);
	const currentProject = $derived(routeProject ?? loadedProject);
	/** The shell reads the chat projects through the same API as the chat page, so they are sent once. */
	const readChatProjects = $derived(loadChatProjects ?? (() => projectChats.projects()));
	/** The projects with a chat (an ask Session); undefined until read, empty when they cannot be. */
	let chatProjects = $state<string[] | undefined>();
	/** The read of chatProjects, which c waits for when pressed before it lands. */
	let chatProjectsRead: Promise<string[]> = Promise.resolve([]);
	$effect(() => {
		let stopped = false;
		const read = readChatProjects();
		chatProjectsRead = read.catch(() => []);
		chatProjectsRead.then((names) => {
			if (!stopped) {
				chatProjects = names;
			}
		});
		return () => {
			stopped = true;
		};
	});
	/** project when it has a chat among names, else null (the global chat). */
	function chatOf(project: string | null, names: readonly string[]): string | null {
		return project !== null && names.includes(project) ? project : null;
	}
	/** The project on screen when it has a chat, else null (the global chat). */
	const chatProject = $derived(chatOf(currentProject, chatProjects ?? []));
	/** Whether c, pressed before the chat projects were read, waits for them. */
	let chatPending = false;
	/**
	 * Goes to the chat of the project on screen when c was pressed, once the
	 * chat projects are read: a project shown after the press is not the one
	 * c was pressed on.
	 */
	/** Opens the page of the task the new-task dialog or page created, closing the dialog. */
	function openCreated(id: string) {
		adding = false;
		go(taskHref({ id }));
	}

	function goChat() {
		if (chatPending) {
			return;
		}
		chatPending = true;
		const project = currentProject;
		void chatProjectsRead.then((names) => go(chatHref(chatOf(project, names))));
	}
	const currentProjectColor = $derived(
		currentProject
			? (projectColors.get(currentProject) ?? projectEntries.find((project) => project.name === currentProject)?.color ?? '')
			: ''
	);
	const railColor = $derived(projectRailColor(currentProjectColor));
	/** The board or list on screen, told of each task stored so it reads until the task shows. */
	let boardPage = $state<{ created: (project: string) => void } | undefined>();
	function openNewTask() {
		adding = true;
	}

	/**
	 * The pages a key goes to, each only where it is not already shown. Shift
	 * tells b from B, not the letter's case: `shift: false` needs Shift up,
	 * and `shift: true` needs it held and takes either case, so Caps Lock
	 * neither turns b into B nor Shift+B (a lowercase b then) into b.
	 */
	const pageKeys = $derived([
		{ key: INBOX_KEY, href: INBOX_HREF, on: route.page !== 'inbox' },
		{ key: SEARCH_KEY, href: SEARCH_PATH, on: route.page !== 'search' },
		{ key: BOARD_KEY, href: BOARD_HREF, on: route.page !== 'board', shift: false },
		{ key: BUILDS_KEY, href: BUILDS_HREF, on: buildsOn && route.page !== 'builds', shift: true },
		{ key: PODS_KEY, href: PODS_HREF, on: podsOn && route.page !== 'pods' },
		{ key: HELP_KEY, href: HELP_HREF, on: route.page !== 'help' },
		// The chat of the project on screen when it has one, the global chat elsewhere.
		{ key: CHAT_KEY, href: chatHref(chatProject), on: route.page !== 'chat' }
	]);

	/** Whether `e` is the page key `k`; without `shift`, Shift is not looked at. */
	function pressed(e: KeyboardEvent, k: { key: string; shift?: boolean }): boolean {
		if (k.shift === undefined) {
			return isShortcut(e, k.key);
		}
		if (e.shiftKey !== k.shift) {
			return false;
		}
		return k.shift ? e.key.toLowerCase() === k.key.toLowerCase() && isShortcut(e, e.key) : isShortcut(e, k.key);
	}

	function projectColorSaved(project: string, color: string) {
		projectColors = new Map(projectColors).set(project, color);
	}

	function keydown(e: KeyboardEvent) {
		if (adding) {
			return;
		}
		if (route.page !== 'new' && isShortcut(e, NEW_TASK_KEY)) {
			e.preventDefault();
			openNewTask();
			return;
		}
		const target = pageKeys.find((k) => k.on && pressed(e, k));
		if (target) {
			e.preventDefault();
			if (target.key === CHAT_KEY && chatProjects === undefined) {
				goChat();
				return;
			}
			go(target.href);
		}
	}
</script>

<svelte:window onkeydown={keydown} onhashchange={followHash} />

{#snippet taskPage(id: string)}
	<TaskPage
		{id}
		load={(id) => loadThread(fetchFn, id)}
		loadSide={(id) => loadSide(fetchFn, id)}
		loadEvents={(uid, after) => loadRunEvents(fetchFn, uid, after)}
		{openSource}
		{commands}
		{relations}
		{tasks}
		{descriptions}
		decide={(decision, id, key, proposals) => sendDecision(fetchFn, decision, id, key, proposals)}
		{attach}
		{snooze}
		{priority}
		{tags}
		{titles}
		{newKey}
		{now}
		onproject={(project) => (loadedProject = project)}
		{globalChat}
		{projectChats}
		{markChatRead}
	/>
{/snippet}


<!-- The board fits the window: what is above its columns stays put while
     the columns scroll, together, in one box under it. -->
<div class="shell" class:fit={route.page === 'board'}>
	<nav class="nav" aria-label="Gordon">
		<div class="brand">
			<img class="portrait" src={avatarURL('gordon')} alt="" />
			<span class="name">gordon</span>
		</div>
		<ul class="links">
			<li>
				<a href={INBOX_HREF} aria-keyshortcuts={INBOX_KEY} aria-current={route.page === 'inbox' ? 'page' : undefined}
					>Inbox <kbd aria-hidden="true">{INBOX_KEY}</kbd></a
				>
			</li>
			<li>
				<a href={SEARCH_PATH} aria-keyshortcuts={SEARCH_KEY} aria-current={route.page === 'search' ? 'page' : undefined}
					>Search <kbd aria-hidden="true">{SEARCH_KEY}</kbd></a
				>
			</li>
			<li>
				<a
					href={BOARD_HREF}
					aria-keyshortcuts={BOARD_KEY}
					aria-current={route.page === 'board' || route.page === 'list' ? 'page' : undefined}
					>Board <kbd aria-hidden="true">{BOARD_KEY}</kbd></a
				>
			</li>
			{#if buildsOn}
				<li>
					<a
						href={BUILDS_HREF}
						aria-keyshortcuts={BUILDS_SHORTCUT}
						aria-current={route.page === 'builds' ? 'page' : undefined}
						>Builds <kbd aria-hidden="true">{BUILDS_KEY}</kbd></a
					>
				</li>
			{/if}
			{#if podsOn}
				<li>
					<a href={PODS_HREF} aria-keyshortcuts={PODS_KEY} aria-current={route.page === 'pods' ? 'page' : undefined}
						>Pods <kbd aria-hidden="true">{PODS_KEY}</kbd></a
					>
				</li>
			{/if}
			<li>
				<a
					href={settingsHref(null)}
					aria-current={route.page === 'settings' || route.page === 'new-project' ? 'page' : undefined}>Settings</a
				>
			</li>
			<li>
				<a href={HELP_HREF} aria-keyshortcuts={HELP_KEY} aria-current={route.page === 'help' ? 'page' : undefined}
					>Help <kbd aria-hidden="true">{HELP_KEY}</kbd></a
				>
			</li>
			<li>
				<a href={CHAT_HREF} aria-keyshortcuts={CHAT_KEY} aria-current={route.page === 'chat' ? 'page' : undefined}
					>Chat <kbd aria-hidden="true">{CHAT_KEY}</kbd></a
				>
			</li>
			<li class="new">
				<button type="button" class="primary" aria-keyshortcuts={NEW_TASK_KEY} onclick={openNewTask}>
					New task <kbd aria-hidden="true">{NEW_TASK_KEY}</kbd>
				</button>
			</li>
		</ul>
		<SidebarProjects
			load={loadProjects}
			current={currentProject}
			colors={projectColors}
			{hideArchived}
			onprojects={(projects) => (projectEntries = projects)}
		/>
		<div class="nav-foot">
			<ThemeToggle />
			<PaletteSelect />
		</div>
	</nav>
	<div class="page" class:project-colored={railColor !== ''} style={railColor ? `--project-color: ${railColor}` : undefined}>
		<header class="top">
			<ProjectMasthead
				{heading}
				project={currentProject}
				chat={chatProject !== null && route.page !== 'chat' ? chatHref(chatProject) : undefined}
			/>
			<div class="top-end">
				<AccountLimitsBar load={loadLimits} />
				<NotificationBell
					api={notifications}
					{alerts}
					currentTask={route.page === 'task' ? route.id : null}
					{now}
					{go}
					{push}
				/>
			</div>
		</header>
		<main class="main">
			{#if route.page === 'inbox'}
				<InboxPage {load} {now} />
			{:else if route.page === 'task'}
				{@render taskPage(route.id)}
			{:else if route.page === 'graph'}
				<ParentPage
					id={route.id}
					load={(id) => loadParent(fetchFn, id)}
					decide={(decision, id, key, proposals) => sendDecision(fetchFn, decision, id, key, proposals)}
					outcome={commands.outcome}
					{now}
					{relations}
					{newKey}
					onproject={(project) => (loadedProject = project)}
				/>
			{:else if route.page === 'history'}
				<HistoryPage
					id={route.id}
					load={(id) => loadThread(fetchFn, id)}
					{now}
					onproject={(project) => (loadedProject = project)}
				/>
			{:else if route.page === 'cost'}
				<CostPage
					id={route.id}
					load={(id) => loadCost(fetchFn, id)}
					{now}
					onproject={(project) => (loadedProject = project)}
				/>
			{:else if route.page === 'board'}
				<BoardPage
					bind:this={boardPage}
					project={route.project}
					load={(project) => loadBoard(fetchFn, project)}
					send={(command, id, key) => sendCommand(fetchFn, command, id, key)}
					mark={(m, project, on) => markProject(fetchFn, m, project, on)}
					loadOptions={tasks.options}
					{commands}
					{newKey}
					{now}
				/>
			{:else if route.page === 'list'}
				<ListPage bind:this={boardPage} project={route.project} load={(project) => loadBoard(fetchFn, project)} {now} />
			{:else if route.page === 'pods'}
				<PodsPage load={pods} {now} />
			{:else if route.page === 'builds'}
				<BuildsPage
					subscribe={builds}
					cancel={(id) => cancelAndWatch(fetchFn, id, (newKey ?? (() => crypto.randomUUID()))())}
					output={{
						stream: (name) => loadBuildOutput(fetchFn, name),
						events: (uid, after) => loadRunEvents(fetchFn, uid, after)
					}}
					{now}
					linked={buildTarget(fragment)}
				/>
			{:else if route.page === 'search'}
				<SearchPage initial={queryOf(search)} search={(q) => searchTasks(fetchFn, q)} replace={replaceURL} {now} />
			{:else if route.page === 'help'}
				<HelpPage />
			{:else if route.page === 'chat'}
				<ChatPage api={globalChat} {projectChats} project={route.project} thread={taskPage} />
			{:else if route.page === 'settings'}
				<SettingsPage
					project={route.project}
					api={settings}
					{tokens}
					{now}
					oncolor={projectColorSaved}
					onproject={(project) => (loadedProject = project)}
					{hideArchived}
					onhidearchived={setHideArchived}
					{globalChat}
					{tags}
					{go}
					{hash}
				/>
			{:else if route.page === 'new-project'}
				<section class="surface new-task">
					<NewProjectPage api={projects} {newKey} />
				</section>
			{:else if route.page === 'new'}
				<section class="surface new-task">
					<NewTaskPanel api={tasks} start="form" {newKey} onopen={openCreated} />
				</section>
			{:else}
				<section class="surface">
					<h2>Nothing here</h2>
					<p>No page has this address. <a href="/">Go to the inbox</a></p>
				</section>
			{/if}
		</main>
	</div>
</div>
{#if adding}
	<NewTaskDialog
		api={tasks}
		project={boardProject(route)}
		{newKey}
		onclose={() => (adding = false)}
		oncreated={(p) => boardPage?.created(p)}
		onopen={openCreated}
	/>
{/if}

<style>
	.shell {
		display: grid;
		grid-template-columns: var(--nav-width) 1fr;
		min-height: 100vh;
	}
	.nav {
		display: flex;
		flex-direction: column;
		background: var(--color-nav-bg);
		color: var(--color-nav-fg);
		padding: var(--space-6) var(--space-4);
	}
	.nav-foot {
		margin-top: auto;
		padding-top: var(--space-6);
	}
	.brand {
		display: flex;
		flex-direction: column;
		align-items: center;
	}
	.portrait {
		width: var(--brand-portrait);
		height: var(--brand-portrait);
		image-rendering: pixelated;
	}
	.links {
		list-style: none;
		margin: var(--space-6) 0 0;
		padding: 0;
	}
	.links a {
		display: block;
		padding: var(--space-1) var(--space-2);
		border-radius: var(--radius-sm);
		color: var(--color-nav-fg);
		text-decoration: none;
	}
	.links a:hover {
		background: var(--color-nav-hover);
	}
	.links a[aria-current='page'] {
		background: var(--color-nav-current);
	}
	.links a:focus-visible,
	.new button:focus-visible {
		outline-color: var(--color-nav-focus);
	}
	.new {
		margin-top: var(--space-4);
	}
	.new button {
		width: 100%;
	}
	.links a kbd {
		float: right;
	}
	.new kbd {
		margin-left: var(--space-1);
		font-weight: 400;
	}
	.new-task {
		max-width: var(--page-narrow);
	}
	.name {
		font-size: var(--font-size-xl);
		font-weight: 700;
	}
	.page {
		display: flex;
		flex-direction: column;
		min-width: 0;
	}
	.page.project-colored {
		border-left: var(--project-rail-width) solid var(--project-color);
	}
	.top {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: var(--space-2) var(--space-4);
		background: var(--color-surface);
		border-bottom: 1px solid var(--color-border);
		padding: var(--space-3) var(--space-6);
	}
	.top-end {
		display: flex;
		align-items: center;
		gap: var(--space-2);
	}
	.main {
		padding: var(--space-6);
	}
	.shell.fit {
		/* dvh, not vh: on iOS Safari 100vh is taller than what the toolbars
		   leave; the shell's 100vh min-height would win over it. */
		height: 100dvh;
		min-height: 0;
	}
	.fit .nav {
		overflow-y: auto;
	}
	.fit .page {
		min-height: 0;
	}
	.fit .main {
		display: flex;
		flex-direction: column;
		flex: 1;
		min-height: 0;
	}
	.main h2 {
		margin-top: 0;
	}
	@media (max-width: 48rem) {
		.page.project-colored {
			border-top: var(--project-rail-width) solid var(--project-color);
			border-left: 0;
		}
	}
</style>
