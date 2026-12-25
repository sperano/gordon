<script lang="ts">
	import { onMount, tick } from 'svelte';
	import ApiTokensCard from './ApiTokensCard.svelte';
	import AskLaneCard from './AskLaneCard.svelte';
	import GlobalChatCard from './GlobalChatCard.svelte';
	import GlobalSettingsCard from './GlobalSettingsCard.svelte';
	import SettingsForm from './SettingsForm.svelte';
	import SettingsNav from './SettingsNav.svelte';
	import SidebarPrefsCard from './SidebarPrefsCard.svelte';
	import TagsCard from './TagsCard.svelte';
	import { failure } from './newtask';
	import { NEW_PROJECT_HREF, settingsSections, type SettingsApi, type SettingsPage } from './settings';
	import type { TokensApi } from './apitokens';
	import type { GlobalChatApi } from './globalchat';
	import type { TagsApi } from './tags';

	interface Props {
		/** The page's project; null for the first configured one. */
		project: string | null;
		api: SettingsApi;
		/** The API tokens section's, which is no project's. */
		tokens: TokensApi;
		now: () => number;
		/** Reports a successfully saved project color to the shell. */
		oncolor?: (project: string, color: string) => void;
		/** Reports the project selected by the settings read to the shell. */
		onproject?: (project: string) => void;
		/** Whether the sidebar hides the archived projects (this browser's choice). */
		hideArchived?: boolean;
		/** Reports a change of that choice to the shell, which keeps it. */
		onhidearchived?: (hide: boolean) => void;
		/** The global chat section's, which is no project's; without it the section is left out. */
		globalChat?: GlobalChatApi;
		/** The tags section's, which is no project's; without it the section is left out. */
		tags?: TagsApi;
		/** Loads another page: the project picker's (location.assign by default). */
		go?: (href: string) => void;
		/** The address's fragment (#global): its section is shown once the page is read. */
		hash?: string;
	}

	let {
		project,
		api,
		tokens,
		now,
		oncolor,
		onproject,
		hideArchived = false,
		onhidearchived = () => {},
		globalChat,
		tags,
		go = (href) => window.location.assign(href),
		hash = ''
	}: Props = $props();

	const uid = $props.id();
	let page = $state<SettingsPage | null | undefined>();
	let error = $state<string | undefined>();
	/** Counts the reads: a fresh form for each, so a reload drops the draft. */
	let reads = $state(0);

	const sections = $derived(settingsSections({ globalChat: globalChat !== undefined, tags: tags !== undefined }));

	async function read() {
		error = undefined;
		try {
			page = await api.load(project);
			if (page) onproject?.(page.project);
			reads += 1;
			if (reads === 1) await showSection();
		} catch (e) {
			error = `Could not read the settings: ${failure(e)}`;
		}
	}

	/** Scrolls to the section the fragment names: the browser's own jump came before the page was read. */
	async function showSection() {
		const id = hash.replace(/^#/, '');
		if (id === '') return;
		await tick();
		document.getElementById(id)?.scrollIntoView();
	}

	async function save(draft: Parameters<SettingsApi['update']>[1], readAt: string) {
		const saved = await api.update(page!.project, draft, readAt);
		oncolor?.(page!.project, saved.color);
		return saved;
	}

	onMount(() => void read());
</script>

<div class="settings-page">
	{#if page}
		<SettingsNav projects={page.projects} current={page.project} {sections} {go} />
	{/if}
	{#if error}
		<div class="error" role="alert">
			<p>{error}</p>
			<button type="button" onclick={read}>Try again</button>
		</div>
	{/if}
	{#if page}
		<div class="columns">
			<section id="project" class="surface main" aria-labelledby={`${uid}-title`}>
				<h2 id={`${uid}-title`}>{page.project} · project settings</h2>
				<p class="muted">
					The defaults a new task of {page.project} takes when it names none. Repository
					<code>{page.repository || 'not set'}</code>, Kelos Workspace <code>{page.workspace || 'not set'}</code>: both are the
					routing configuration's, not editable here.
				</p>
				{#if page.settings}
					{#key reads}
						<SettingsForm
							{page}
							settings={page.settings}
							{save}
							onreload={read}
							{now}
						/>
					{/key}
				{:else}
					<p class="muted">
						{page.project} has no settings yet: the worker creates them, from the routing and dispatch configurations,
						the next time it starts. Until then a new task takes the configuration's agent and do.
					</p>
				{/if}
				<AskLaneCard project={page.project} lane={page.askLane} {now} />
			</section>
			<aside class="surface side" aria-labelledby={`${uid}-new`}>
				<h2 id={`${uid}-new`}>New project</h2>
				<p class="muted">
					One form: repository, visibility, license, AgentConfigs, CI checks. It creates the onboarding task whose agent
					opens the declaration pull request; once you merge it, the deployment's onboard runner creates the project.
				</p>
				<p><a href={NEW_PROJECT_HREF}>New project</a></p>
			</aside>
		</div>
	{:else if page === null}
		<p class="muted">No project is configured: there are no settings to show.</p>
	{:else if !error}
		<p class="muted">Reading the settings…</p>
	{/if}
	{#if page}
		<div id="global" class="anchor">
			<GlobalSettingsCard settings={page.global} save={api.updateGlobal} onsaved={(g) => (page = { ...page!, global: g })} />
		</div>
	{/if}
	{#if globalChat}
		<div id="global-chat" class="anchor"><GlobalChatCard api={globalChat} /></div>
	{/if}
	{#if tags}
		<div id="tags" class="anchor"><TagsCard api={tags} presets={page?.colorPresets ?? []} /></div>
	{/if}
	<div id="sidebar" class="anchor"><SidebarPrefsCard {hideArchived} {onhidearchived} /></div>
	<div id="api-tokens" class="anchor"><ApiTokensCard api={tokens} {now} /></div>
</div>

<style>
	.settings-page {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		max-width: var(--page-wide);
	}
	.anchor {
		display: flex;
		flex-direction: column;
	}
	.columns {
		display: flex;
		flex-wrap: wrap;
		align-items: flex-start;
		gap: var(--space-4);
	}
	.main {
		display: flex;
		flex: 3;
		flex-direction: column;
		gap: var(--space-4);
		min-width: min(100%, 28rem);
	}
	.side {
		flex: 1;
		min-width: min(100%, 16rem);
	}
	.main,
	.side {
		box-sizing: border-box;
		overflow-wrap: anywhere;
	}
	h2,
	.muted,
	.side p,
	.error p {
		margin: 0;
	}
	.side {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
	}
	.muted {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.error {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2) var(--space-4);
		padding: var(--space-2) var(--space-4);
		border-radius: var(--radius-sm);
		color: var(--color-danger);
		background: var(--color-danger-bg);
	}
</style>
