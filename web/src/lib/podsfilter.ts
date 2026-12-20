// The pods page's filters: the infrastructure pods (the agents' image
// pullers, the cluster triage watcher) hidden unless the owner shows them,
// each choice kept in localStorage.
import type { Pod } from './pods';

/** Pods of one application (app.kubernetes.io/name) the page hides by default. */
export interface HiddenApp {
	/** The app name Gordon describes the pod by; also the app's key in the shown set. */
	app: string;
	/** The other app names whose pods the same checkbox shows. */
	aliases?: readonly string[];
	/** The checkbox's label. */
	label: string;
	/** The localStorage key of the owner's choice ("true" shows the pods). */
	storageKey: string;
}

/** The DaemonSets that pre-pull the runner images on every node, one per architecture. */
export const IMAGE_PULLER: HiddenApp = {
	app: 'kelos-agent-image-puller',
	aliases: ['kelos-agent-image-puller-amd64'],
	label: 'Show the image pullers',
	storageKey: 'gordon.pods.showImagePuller'
};

/** The Deployment that watches for failed pods and starts cluster triage. */
export const TRIAGE_WATCHER: HiddenApp = {
	app: 'cluster-triage-watcher',
	label: 'Show the cluster triage watcher',
	storageKey: 'gordon.pods.showTriageWatcher'
};

/** Every app the page hides by default, in the order of their checkboxes. */
export const HIDDEN_APPS: readonly HiddenApp[] = [IMAGE_PULLER, TRIAGE_WATCHER];

/** Whether a hidden app's pods are shown before the owner chooses. */
export const DEFAULT_SHOW = false;

/** Whether p is one of app's pods, under its name or one of its aliases. */
export function isAppPod(p: Pod, app: HiddenApp): boolean {
	return p.kind === 'OTHER' && (p.description === app.app || (app.aliases ?? []).includes(p.description));
}

/** pods, without those of every app in HIDDEN_APPS that show does not name (by app name). */
export function shownPods(pods: Pod[], show: ReadonlySet<string>): Pod[] {
	const hidden = HIDDEN_APPS.filter((a) => !show.has(a.app));
	return pods.filter((p) => !hidden.some((a) => isAppPod(p, a)));
}

/** The owner's choice for app in store; the default when unset, unknown or unreadable. */
export function loadShow(store: Storage | undefined, app: HiddenApp): boolean {
	let value: string | null = null;
	try {
		value = store?.getItem(app.storageKey) ?? null;
	} catch {
		return DEFAULT_SHOW;
	}
	if (value === 'true' || value === 'false') {
		return value === 'true';
	}
	return DEFAULT_SHOW;
}

/** The apps in HIDDEN_APPS the owner chose to show, read from store. */
export function loadShown(store: Storage | undefined): Set<string> {
	return new Set(HIDDEN_APPS.filter((a) => loadShow(store, a)).map((a) => a.app));
}

/** Keeps show for app in store; a store that refuses (full, disabled) keeps it for this page only. */
export function saveShow(store: Storage | undefined, app: HiddenApp, show: boolean) {
	try {
		store?.setItem(app.storageKey, String(show));
	} catch {
		// The choice still applies to the page.
	}
}
