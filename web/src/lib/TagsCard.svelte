<script lang="ts">
	// The owner's tags: each one's colour and name, saved together, and its
	// deletion, which takes it off every task and so asks first. A tag is
	// created by putting it on a task.
	import { onMount } from 'svelte';
	import { failure } from './newtask';
	import TagRow from './TagRow.svelte';
	import type { Tag, TagsApi } from './tags';

	interface Props {
		api: TagsApi;
	}

	let { api }: Props = $props();

	const uid = $props.id();
	let tags = $state<Tag[] | undefined>();
	let error = $state<string | undefined>();

	async function read() {
		error = undefined;
		try {
			tags = await api.list();
		} catch (e) {
			error = `Could not read the tags: ${failure(e)}`;
		}
	}

	onMount(() => void read());
</script>

<section class="surface tags" aria-labelledby={`${uid}-title`}>
	<h2 id={`${uid}-title`}>Tags</h2>
	<p class="muted">Tags group tasks across projects. Add one from a task's page; rename, recolour or delete it here.</p>
	{#if error}<p class="error" role="alert">{error}</p>{/if}
	{#if tags && tags.length === 0}
		<p class="muted">No tag yet.</p>
	{:else if tags}
		<ul>
			{#each tags as tag (tag.name)}
				<TagRow {tag} {api} onchange={read} />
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
