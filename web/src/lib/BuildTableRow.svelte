<script lang="ts">
	// One build of the builds list: a table row with its state, its id (a
	// link to itself, to reference it), queue, node, commit, age and facts, its output toggle and cancel; its
	// output, when shown, in a row of its own under it. The build a link
	// named (linked) is marked, scrolled to and shows its output.
	import { formatTime } from '../run/lib/format';
	import BuildCancel from './BuildCancel.svelte';
	import BuildOutputPanel from './BuildOutputPanel.svelte';
	import type { OutputReaders } from './buildoutput';
	import type { BuildPlace } from './buildslist';
	import type { Build } from './builds';
	import {
		artifactText,
		attemptText,
		buildHref,
		type CancelControls,
		dueText,
		durationText,
		FACT_SEP,
		failureText,
		finishedLabel,
		mergedText,
		momentOf,
		momentText,
		parseResult,
		reasonText,
		requestText,
		shortSha,
		stateTone
	} from './buildsview';

	interface Props {
		build: Build;
		place: BuildPlace;
		/** The time the ages are measured against (ms since the epoch). */
		now: number;
		/** The table's column count, which the output row spans. */
		columns: number;
		/** Absent: no cancel (a finished build, or a snapshot that is not live). */
		cancel?: CancelControls;
		output: OutputReaders;
		/** Whether the page's link named this build (/builds#build-<id>). */
		linked?: boolean;
	}

	let { build, place, now, columns, cancel, output, linked = false }: Props = $props();

	let showOutput = $state(false);

	/** Shows the linked build: its output open, scrolled into view. */
	const reveal = (el: HTMLElement) => {
		showOutput = true;
		el.scrollIntoView?.({ block: 'center' });
	};

	const moment = $derived(momentOf(build));
	const pin = $derived(parseResult(build.result).pinPullRequest);
	const failure = $derived(failureText(build));
	const facts = $derived(
		[artifactText(build), requestText(build), dueText(build, now), durationText(build), attemptText(build), mergedText(build)].filter(
			(f) => f !== ''
		)
	);
</script>

<tr class="build {place}" class:linked data-id={build.id} {@attach linked ? reveal : undefined}>
	<td class="state"><span class="chip {stateTone(build)}">{finishedLabel(build)}</span></td>
	<td class="id"><a class="mono" href={buildHref(build.id)} title="Link to build {build.id}">{build.id}</a></td>
	<td class="image">{build.image}</td>
	<td class="env">{build.environment}</td>
	<td class="node">{build.node ?? ''}</td>
	<td class="sha">{#if build.sha}<code title={build.sha}>{shortSha(build.sha)}</code>{/if}</td>
	<td class="when"><time datetime={moment.at} title={formatTime(moment.at)}>{momentText(moment, now)}</time></td>
	<td class="details">
		{#if facts.length > 0}<span class="facts">{facts.join(FACT_SEP)}</span>{/if}
		{#if pin}<a href={pin} target="_blank" rel="noopener noreferrer">pin PR</a>{/if}
		{#if build.reason && !failure}<div class="note">{reasonText(build.reason, now)}</div>{/if}
		{#if failure}<div class="failure">{failure}</div>{/if}
	</td>
	<td class="act">
		{#if build.taskName}
			<button type="button" title={build.taskName} aria-expanded={showOutput} onclick={() => (showOutput = !showOutput)}>
				{showOutput ? 'Hide output' : 'Output'}
			</button>
		{/if}
		{#if cancel}<BuildCancel id={build.id} {cancel} />{/if}
	</td>
</tr>
{#if build.taskName && showOutput}
	<tr class="output">
		<td colspan={columns}>
			<span class="note mono">{build.taskName}</span>
			<BuildOutputPanel taskName={build.taskName} read={output} />
		</td>
	</tr>
{/if}

<style>
	td {
		padding: var(--space-1) var(--space-3);
		text-align: left;
		border-bottom: 1px solid var(--color-border);
		vertical-align: baseline;
	}
	.linked {
		outline: var(--focus-ring);
		outline-offset: -2px;
	}
	.state,
	.id,
	.image,
	.env,
	.node,
	.sha,
	.when {
		white-space: nowrap;
	}
	.env,
	.node,
	.when,
	.facts,
	.note {
		color: var(--color-muted);
	}
	code,
	.mono {
		font-family: var(--font-mono);
		font-size: var(--font-size-xs);
	}
	.details a {
		margin-left: var(--space-2);
	}
	.failure {
		color: var(--color-danger);
		overflow-wrap: anywhere;
	}
	.act {
		white-space: nowrap;
		text-align: right;
	}
	.act :global(.confirm) {
		justify-content: flex-end;
	}
	.output td {
		padding: var(--space-2) var(--space-3);
	}
</style>
