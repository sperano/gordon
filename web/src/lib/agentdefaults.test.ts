import { describe, expect, it } from 'vitest';
import {
	answeringSession,
	globalAgentLabel,
	globalAgentNames,
	inheritLabel,
	sessionAgentLabel,
	sessionAgentNames,
	sessionAgentProblem
} from './agentdefaults';

const SESSIONS = [
	{ session: 'ask-gordon', agent: 'claude-fable' },
	{ session: 'ask-gordon-gpt', agent: 'gpt-sol' }
];

describe('agent defaults', () => {
	it.each([
		['the project level', ['gpt-sol', 'claude-fable'], 'ask-gordon-gpt'],
		['the global level under none', [null, 'gpt-sol'], 'ask-gordon-gpt'],
		['the next level past one no Session runs', ['deepseek', 'gpt-sol'], 'ask-gordon-gpt'],
		['the ask Session without a level', [null, null], 'ask-gordon'],
		['the ask Session when no level runs', ['deepseek', 'qwen-coder'], 'ask-gordon']
	])('answers with %s', (_what, levels, want) => {
		expect(answeringSession(levels, SESSIONS)?.session).toBe(want);
	});

	it('has no answering Session without Sessions', () => {
		expect(answeringSession(['gpt-sol'], [])).toBeNull();
	});

	it('names what following the global agent answers with, and why', () => {
		expect(inheritLabel('gpt-sol', SESSIONS)).toBe('Global setting (gpt-sol)');
		expect(inheritLabel(null, SESSIONS)).toBe('Global setting (none: claude-fable, the ask Session)');
		expect(inheritLabel('deepseek', SESSIONS)).toBe(
			'Global setting (deepseek has no Session here: claude-fable, the ask Session)'
		);
		expect(inheritLabel('gpt-sol', [])).toBe('Global setting');
	});

	it("offers the Sessions' agents, and keeps a stored one no Session runs", () => {
		expect(sessionAgentNames(null, SESSIONS)).toEqual(['claude-fable', 'gpt-sol']);
		expect(sessionAgentNames('gpt-sol', SESSIONS)).toEqual(['claude-fable', 'gpt-sol']);
		expect(sessionAgentNames('deepseek', SESSIONS)).toEqual(['deepseek', 'claude-fable', 'gpt-sol']);
		expect(sessionAgentLabel('gpt-sol', SESSIONS)).toBe('gpt-sol (ask-gordon-gpt)');
		expect(sessionAgentLabel('deepseek', SESSIONS)).toBe('deepseek (no Session runs it)');
	});

	it('refuses only an agent no Session of the project runs', () => {
		expect(sessionAgentProblem(null, SESSIONS)).toBeNull();
		expect(sessionAgentProblem('gpt-sol', SESSIONS)).toBeNull();
		expect(sessionAgentProblem('deepseek', SESSIONS)).toBe('No Session of this project runs deepseek: pick another.');
	});

	it('offers every configured agent globally, and keeps a stored one the configuration lost', () => {
		const agents = ['claude-opus', 'gpt-sol'];
		expect(globalAgentNames(null, agents)).toEqual(agents);
		expect(globalAgentNames('retired', agents)).toEqual(['retired', 'claude-opus', 'gpt-sol']);
		expect(globalAgentLabel('gpt-sol', agents)).toBe('gpt-sol');
		expect(globalAgentLabel('retired', agents)).toBe('retired (no longer configured)');
	});
});
