// The pods page's image puller filter: which pods are the agents' image
// puller's, and the owner's choice to show them, kept in localStorage.
import type { Pod } from './pods';

/**
 * The app name (app.kubernetes.io/name) of the DaemonSet that pre-pulls
 * the runner images on every node: Gordon describes another pod by it.
 */
export const IMAGE_PULLER_APP = 'kelos-agent-image-puller';

/** The localStorage key of the owner's choice ("true" shows the puller). */
export const SHOW_IMAGE_PULLER_STORAGE_KEY = 'gordon.pods.showImagePuller';

/** Whether the image puller is shown before the owner chooses. */
export const DEFAULT_SHOW_IMAGE_PULLER = false;

/** Whether p is one of the image puller's pods. */
export function isImagePuller(p: Pod): boolean {
	return p.kind === 'OTHER' && p.description === IMAGE_PULLER_APP;
}

/** pods, without the image puller's unless show. */
export function shownPods(pods: Pod[], show: boolean): Pod[] {
	return show ? pods : pods.filter((p) => !isImagePuller(p));
}

/** The owner's choice in store; the default when unset, unknown or unreadable. */
export function loadShowImagePuller(store: Storage | undefined): boolean {
	let value: string | null = null;
	try {
		value = store?.getItem(SHOW_IMAGE_PULLER_STORAGE_KEY) ?? null;
	} catch {
		return DEFAULT_SHOW_IMAGE_PULLER;
	}
	if (value === 'true' || value === 'false') {
		return value === 'true';
	}
	return DEFAULT_SHOW_IMAGE_PULLER;
}

/** Keeps show in store; a store that refuses (full, disabled) keeps it for this page only. */
export function saveShowImagePuller(store: Storage | undefined, show: boolean) {
	try {
		store?.setItem(SHOW_IMAGE_PULLER_STORAGE_KEY, String(show));
	} catch {
		// The choice still applies to the page.
	}
}
