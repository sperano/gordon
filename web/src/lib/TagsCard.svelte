<script lang="ts">
	// The owner's tags: each one's colour and name, saved together, and its
	// deletion, which takes it off every task and so asks first. A tag is
	// created by putting it on a task.
	import { onMount } from 'svelte';
	import { failure } from './newtask';
	import TagRow from './TagRow.svelte';
	import type { Refusal, Tag, TagsApi } from './tags';

	interface Props {
		api: TagsApi;
		/** The colours offered before the free picker (the project settings' presets). */
		presets?: string[];
	}

	let { api, presets = [] }: Props = $props();

	const uid = $props.id();
	let tags = $state<Tag[] | undefined>();
	let error = $state<string | undefined>();
	// A row's refused write whose tag the read after it no longer lists
	// (renamed or deleted elsewhere): its row is gone, so the card says it.
	let lost = $state<string | undefined>();

	// The newest read issued: an older one's answer is dropped, since a
	// later read, issued after a save or deletion, supersedes it.
	let latest = 0;

	async function read(refused?: Refusal) {
		const mine = ++latest;
		error = undefined;
		lost = undefined;
		try {
			const got = await api.list();
			if (mine !== latest) return;
			tags = got;
			if (refused && !got.some((t) => t.name === refused.tag)) {
				lost = `Could not change ${refused.tag}: ${refused.error}`;
			}
		} catch (e) {
			// The rows read before are dropped: after a save they would
			// show the old name, and saving it again would find no such tag.
			if (mine === latest) {
				tags = undefined;
				error = `Could not read the tags: ${failure(e)}`;
			}
		}
	}

	onMount(() => void read());
</script>

<section class="surface tags" aria-labelledby={`${uid}-title`}>
	<h2 id={`${uid}-title`}>Tags</h2>
	<p class="muted">Tags group tasks across projects. Add one from a task's page; rename, recolour or delete it here.</p>
	{#if error}
		<p class="error" role="alert">{error}</p>
		<button type="button" onclick={() => read()}>Try again</button>
	{/if}
	{#if lost}
		<p class="error" role="alert">{lost}</p>
	{/if}
	{#if tags && tags.length === 0}
		<p class="muted">No tag yet.</p>
	{:else if tags}
		<ul>
			<!-- Keyed by colour too: a tag recoloured elsewhere gets a fresh row, its draft from the new colour. -->
			{#each tags as tag (tag.color + tag.name)}
				<TagRow {tag} {api} {presets} onchange={read} />
			{/each}
		</ul>
	{:else if !error}
		<p class="muted">Reading the tags…</p>
	{/if}
</section>

<style>
	h2 {
		margin: 0 0 var(--space-2);
	}
	ul {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.muted {
		color: var(--color-muted);
	}
	.error {
		color: var(--color-danger);
	}
</style>
