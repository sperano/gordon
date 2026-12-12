import type { TransitionConfig } from 'svelte/transition';
import { slide } from 'svelte/transition';

const REDUCED_MOTION_QUERY = '(prefers-reduced-motion: reduce)';

/** How long a transient notice takes to collapse and fade away. */
export const NOTICE_OUTRO_MS = 240;

/** Collapses a notice without motion when the reader asked for less of it. */
export function noticeOutro(node: Element): TransitionConfig {
	if (window.matchMedia?.(REDUCED_MOTION_QUERY).matches) {
		return { duration: 0 };
	}
	return slide(node, { duration: NOTICE_OUTRO_MS });
}
