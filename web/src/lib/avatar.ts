const AVATAR_ORIGIN = 'https://assets.spe.quebec';

/** The same versioned account portraits Authentik publishes to Vikunja. */
const AVATARS: Readonly<Record<string, string>> = {
	chatgpt: 'chatgpt.png?v=49b18b552464',
	'claude-fable': 'claude-fable.png?v=8fb494d9be52',
	'claude-haiku': 'claude-haiku.png?v=f1ebf5be9e15',
	'claude-opus': 'claude-opus.png?v=e28970021518',
	'claude-sonnet': 'claude-sonnet.png?v=ba814e9352e8',
	claude: 'claude.png?v=25da16dfe305',
	deepseek: 'deepseek.png?v=e3d17519949b',
	eric: 'eric.png?v=bd41e0279517',
	gordon: 'gordon-8-bit.png?v=033d2e67386e',
	'gpt-astra': 'gpt-astra.png?v=ed20934f54e6',
	'gpt-sol': 'gpt-sol.png?v=cc55c2db10d8',
	'qwen-coder': 'qwen-coder.png?v=146c1a9101d5'
};

/** A known Vikunja account's published avatar, or null for an initial. */
export function avatarURL(account: string): string | null {
	const key = account.toLowerCase();
	if (!Object.hasOwn(AVATARS, key)) return null;
	return `${AVATAR_ORIGIN}/avatars/${AVATARS[key]}`;
}
