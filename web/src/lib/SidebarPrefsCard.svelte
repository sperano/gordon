<script lang="ts">
	// The settings page's sidebar section: this browser's choices for the
	// navigation, which apply at once (no save).
	interface Props {
		/** Whether the sidebar hides the archived projects. */
		hideArchived: boolean;
		/** Reports the owner's new choice to the shell, which keeps it. */
		onhidearchived: (hide: boolean) => void;
	}

	let { hideArchived, onhidearchived }: Props = $props();

	const uid = $props.id();
</script>

<section class="surface sidebar-prefs" aria-labelledby={`${uid}-title`}>
	<h2 id={`${uid}-title`}>Sidebar</h2>
	<p class="muted">Kept in this browser. The project on screen stays listed even when archived.</p>
	<label>
		<input
			type="checkbox"
			checked={hideArchived}
			onchange={(e) => onhidearchived((e.currentTarget as HTMLInputElement).checked)}
		/>
		Hide the archived projects
	</label>
</section>

<style>
	.sidebar-prefs {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		max-width: var(--page-wide);
		box-sizing: border-box;
	}
	h2,
	p {
		margin: 0;
	}
	.muted {
		color: var(--color-muted);
		font-size: var(--font-size-sm);
	}
	label {
		display: inline-flex;
		align-items: center;
		gap: var(--space-2);
	}
</style>
