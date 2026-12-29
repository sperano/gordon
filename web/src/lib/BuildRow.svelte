<script lang="ts">
	// One build of a queue: its state, its id (a link to itself, to
	// reference it), commit, facts and age; the pin PR link when the runner
	// opened one; the output of its Kelos Task, on demand; the cancel of a running or pending build, behind a
	// confirmation. The build a link named (linked) is marked, scrolled to
	// and shows its output.
	import { formatTime } from '../run/lib/format';
	import BuildCancel from './BuildCancel.svelte';
	import BuildOutputPanel from './BuildOutputPanel.svelte';
	import type { OutputReaders } from './buildoutput';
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
		/** The time the ages are measured against (ms since the epoch). */
		now: number;
		/** Absent: no cancel (a finished build, or a snapshot that is not live). */
		cancel?: CancelControls;
		/** Reads the output of the build's Task; absent: no output shown. */
		output?: OutputReaders;
		/** Whether the page's link named this build (/builds#build-<id>). */
		linked?: boolean;
	}

	let { build, now, cancel, output, linked = false }: Props = $props();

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

<li class="build" class:linked data-id={build.id} {@attach linked ? reveal : undefined}>
	<div class="what">
		<span class="chip {stateTone(build)}">{finishedLabel(build)}</span>
		<a class="id mono" href={buildHref(build.id)} title="Link to build {build.id}">{build.id}</a>
		{#if build.sha}<code class="sha" title={build.sha}>{shortSha(build.sha)}</code>{/if}
		<time datetime={moment.at} title={formatTime(moment.at)}>{momentText(moment, now)}</time>
		{#if facts.length > 0}<span class="facts">{facts.join(FACT_SEP)}</span>{/if}
		{#if pin}<a href={pin} target="_blank" rel="noopener noreferrer">pin PR</a>{/if}
	</div>
	{#if build.reason && !failure}<div class="note">{reasonText(build.reason, now)}</div>{/if}
	{#if failure}<div class="failure">{failure}</div>{/if}
	{#if build.taskName}
		<div class="note task">
			<span class="mono">{build.taskName}</span>
			{#if output}
				<button type="button" aria-expanded={showOutput} onclick={() => (showOutput = !showOutput)}>
					{showOutput ? 'Hide output' : 'Output'}
				</button>
			{/if}
		</div>
		{#if output && showOutput}<BuildOutputPanel taskName={build.taskName} read={output} />{/if}
	{/if}
	{#if cancel}
		<div class="act"><BuildCancel id={build.id} {cancel} /></div>
	{/if}
</li>

<style>
	.build {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		gap: var(--space-1) var(--space-3);
		padding: var(--space-2) 0;
		border-top: 1px solid var(--color-border);
	}
	.linked {
		outline: var(--focus-ring);
		outline-offset: var(--space-1);
		border-radius: var(--radius-sm);
	}
	.what,
	.note,
	.failure {
		grid-column: 1;
	}
	.task {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.what {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-1) var(--space-3);
	}
	.id {
		overflow-wrap: anywhere;
	}
	.sha,
	.mono {
		font-family: var(--font-mono);
		font-size: var(--font-size-xs);
	}
	time,
	.facts,
	.note {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	.failure {
		color: var(--color-danger);
		font-size: var(--font-size-sm);
		overflow-wrap: anywhere;
	}
	.act {
		grid-column: 2;
		grid-row: 1 / span 4;
		align-self: start;
	}
</style>
