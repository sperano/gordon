// The app's global keys, bare (no Ctrl, Cmd or Alt) and outside text
// fields: App binds them, the help page lists them.

/** The key that opens the quick-add line from any page. */
export const NEW_TASK_KEY = 'n';
/** The key that goes to the inbox from any other page. */
export const INBOX_KEY = 'i';
export const INBOX_HREF = '/';
/** The key that goes to the search page from any other page. */
export const SEARCH_KEY = '/';
/** The key that goes to the chat of the project on screen, else the global chat (globalchat.ts CHAT_HREF), from any other page. */
export const CHAT_KEY = 'c';
/** The key that goes to every project's board from any page but a board. */
export const BOARD_KEY = 'b';
export const BOARD_HREF = '/board';
/** The key (Shift+b) that goes to the builds page, while its link shows. */
export const BUILDS_KEY = 'B';
export const BUILDS_HREF = '/builds';
/** BUILDS_KEY as aria-keyshortcuts names it. */
export const BUILDS_SHORTCUT = 'Shift+B';
/** The key that goes to the pods page, while its link shows. */
export const PODS_KEY = 'p';
/** The key (Shift+/ on most layouts) that goes to the help page. */
export const HELP_KEY = '?';
export const HELP_HREF = '/help';

/** One global key as the help page lists it. */
export interface Shortcut {
	/** The key as the page shows it. */
	keys: string;
	/** What it does. */
	does: string;
}

/** Every global key, in the navigation's order. */
export const GLOBAL_SHORTCUTS: Shortcut[] = [
	{ keys: INBOX_KEY, does: 'Go to the inbox' },
	{ keys: SEARCH_KEY, does: 'Go to the search page' },
	{ keys: BOARD_KEY, does: "Go to every project's board" },
	{ keys: BUILDS_SHORTCUT, does: 'Go to the image builds (when builds are on)' },
	{ keys: PODS_KEY, does: "Go to the agents' pods (when pods are on)" },
	{ keys: HELP_KEY, does: 'Go to this help page' },
	{ keys: CHAT_KEY, does: "Go to the chat of the project on screen (one with an ask Session), or the global chat" },
	{ keys: NEW_TASK_KEY, does: 'Open the quick-add line' }
];
