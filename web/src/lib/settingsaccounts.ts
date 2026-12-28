// The subscription accounts' settings of the global settings: each
// account a runner lists, with the owner's setting of it.

/** The owner's setting of a subscription account (GlobalSettings.accounts). */
export interface AccountSetting {
	name: string;
	/** Whether the owner left it on. */
	enabled: boolean;
	/** The last day it stays on (YYYY-MM-DD, America/Los_Angeles); null for no end. */
	enabledUntil: string | null;
	/** Whether it is a runner's default account, which cannot be turned off or given an end. */
	default: boolean;
	/** Whether it is offered now: enabled, and before the end of enabledUntil's day. */
	offered: boolean;
}

/** An account's setting, as an edit of the global settings sends it. */
export interface AccountSettingInput {
	name: string;
	enabled: boolean;
	enabledUntil: string | null;
}

/** How an account's setting reads on its row: on, off, or on until / ended
 * on its last day. */
export function accountStateLabel(a: AccountSetting): string {
	if (!a.enabled) {
		return 'off';
	}
	if (a.enabledUntil) {
		return a.offered ? `on until ${a.enabledUntil}` : `ended on ${a.enabledUntil}`;
	}
	return 'on';
}

/** Why the default account's toggle and end date are disabled. */
export const DEFAULT_ACCOUNT_REASON = "The runner's default account: it cannot be turned off or given an end date.";

/** accounts with name's setting replaced by enabled and enabledUntil, as
 * the mutation takes every account once (one left out would turn it back
 * on, with no end). */
export function withAccountSetting(
	accounts: AccountSetting[],
	name: string,
	enabled: boolean,
	enabledUntil: string | null
): AccountSettingInput[] {
	return accounts.map((a) => (a.name === name ? { name, enabled, enabledUntil } : { name: a.name, enabled: a.enabled, enabledUntil: a.enabledUntil }));
}
