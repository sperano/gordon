import { describe, expect, it } from 'vitest';
import { avatarURL } from './avatar';

describe('avatarURL', () => {
	it('uses the versioned Vikunja portraits for the owner, Gordon and agents', () => {
		expect(avatarURL('eric')).toBe('https://assets.spe.quebec/avatars/eric.png?v=bd41e0279517');
		expect(avatarURL('GORDON')).toBe('https://assets.spe.quebec/avatars/gordon-8-bit.png?v=033d2e67386e');
		expect(avatarURL('claude-opus')).toBe('https://assets.spe.quebec/avatars/claude-opus.png?v=e28970021518');
		expect(avatarURL('gpt-sol')).toBe('https://assets.spe.quebec/avatars/gpt-sol.png?v=cc55c2db10d8');
	});

	it('does not construct an asset path for an unknown author', () => {
		expect(avatarURL('somebody/else')).toBeNull();
		expect(avatarURL('constructor')).toBeNull();
		expect(avatarURL('__proto__')).toBeNull();
	});
});
