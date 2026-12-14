import { describe, expect, it } from 'vitest';
import type { Fetch } from './api';
import { GLOBAL_CHAT_QUERY, globalChatApi, modelLine, SET_TEMPLATE_MUTATION, templateLabel } from './globalchat';
import { CLAUDE, CODEX, globalChat, session } from './globalchat.fixture';

/** A fetch answering data, recording each request's body. */
function recording(data: unknown) {
	const bodies: { query: string; variables: Record<string, unknown> }[] = [];
	const fetchFn: Fetch = async (_input, init) => {
		bodies.push(JSON.parse(init.body as string));
		return new Response(JSON.stringify({ data }), { status: 200 });
	};
	return { bodies, fetchFn };
}

describe('globalChatApi', () => {
	it('reads the global chat', async () => {
		const { bodies, fetchFn } = recording({ globalChat: globalChat() });
		expect(await globalChatApi(fetchFn).load()).toEqual(globalChat());
		expect(bodies).toEqual([{ query: GLOBAL_CHAT_QUERY, variables: {} }]);
	});

	it('chooses a template by name', async () => {
		const answer = globalChat({ session: session({ chosen: CODEX, switching: true }) });
		const { bodies, fetchFn } = recording({ setGlobalChatTemplate: answer });
		expect(await globalChatApi(fetchFn).setTemplate('codex')).toEqual(answer);
		expect(bodies).toEqual([{ query: SET_TEMPLATE_MUTATION, variables: { template: 'codex' } }]);
	});
});

describe('modelLine', () => {
	it('names the running template alone once it runs the chosen one', () => {
		expect(modelLine(session())).toEqual({ running: CLAUDE, switchingTo: null });
	});

	it('names the chosen template while switching to it', () => {
		expect(modelLine(session({ chosen: CODEX, switching: true }))).toEqual({ running: CLAUDE, switchingTo: CODEX });
	});
});

describe('templateLabel', () => {
	it('names the variant, then the model', () => {
		expect(templateLabel(CLAUDE)).toBe('claude-opus · claude-opus-5-5[1m]');
	});
});
