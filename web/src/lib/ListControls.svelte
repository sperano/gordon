<script lang="ts">
	// The list's filter, its closed-tasks switch and its column picker.
	import { COLUMN_LABELS, LIST_COLUMNS, toggleColumn, type ListPrefs } from './tasklist';

	interface Props {
		prefs: ListPrefs;
		/** The text a row's title or #id must hold. */
		filter: string;
		onchange: (prefs: ListPrefs) => void;
	}

	let { prefs, filter = $bindable(), onchange }: Props = $props();
</script>

<div class="controls">
	<input type="search" placeholder="Filter by title or #id" aria-label="Filter tasks" bind:value={filter} />
	<label>
		<input
			type="checkbox"
			checked={prefs.showClosed}
			onchange={(e) => onchange({ ...prefs, showClosed: e.currentTarget.checked })}
		/>
		Show closed tasks
	</label>
	<details class="columns">
		<summary>Columns</summary>
		<fieldset>
			<legend>Columns shown</legend>
			{#each LIST_COLUMNS as column (column)}
				<label>
					<input
						type="checkbox"
						checked={prefs.columns.includes(column)}
						disabled={column === 'title'}
						onchange={(e) => onchange({ ...prefs, columns: toggleColumn(prefs.columns, column, e.currentTarget.checked) })}
					/>
					{column === 'id' ? 'ID' : COLUMN_LABELS[column]}
				</label>
			{/each}
		</fieldset>
	</details>
</div>

<style>
	.controls {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2) var(--space-4);
	}
	.columns {
		position: relative;
	}
	.columns summary {
		cursor: pointer;
	}
	fieldset {
		position: absolute;
		z-index: 1;
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		margin: var(--space-1) 0 0;
		padding: var(--space-2) var(--space-3);
		background: var(--color-surface);
		border: 1px solid var(--color-border);
		border-radius: var(--radius-sm);
	}
	legend {
		position: absolute;
		width: 1px;
		height: 1px;
		overflow: hidden;
		clip-path: inset(50%);
	}
	label {
		white-space: nowrap;
	}
</style>
