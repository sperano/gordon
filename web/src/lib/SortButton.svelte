<script lang="ts">
	// A sortable table's column header button: sorts by the column, marked
	// with the direction when the table is sorted by it. The header cell
	// around it carries aria-sort (tablesort's ariaSort).
	import type { SortDirection } from './tablesort';

	interface Props {
		label: string;
		/** The direction the table is sorted by this column in; none when sorted by another. */
		direction: SortDirection | undefined;
		onsort: () => void;
	}

	let { label, direction, onsort }: Props = $props();
</script>

<button type="button" onclick={onsort}>
	{label}{#if direction}<span aria-hidden="true">{direction === 'asc' ? ' ▲' : ' ▼'}</span>{/if}
</button>

<style>
	button {
		padding: 0;
		font: inherit;
		font-weight: 700;
		color: inherit;
		background: none;
		border: none;
		cursor: pointer;
		white-space: nowrap;
	}
</style>
