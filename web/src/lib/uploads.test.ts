import { afterEach, describe, expect, it, vi } from 'vitest';
import { ApiError, TIMEOUT_MESSAGE, type Fetch } from './api';
import { FILE_NAME_HEADER, MAX_ATTACHMENTS, MAX_UPLOAD_BYTES, UPLOAD_PATH, UPLOAD_TIMEOUT_MS, uploadFile, uploadProblem } from './uploads';

function answering(status: number, body: string): { fetchFn: Fetch; calls: [string, RequestInit][] } {
	const calls: [string, RequestInit][] = [];
	const fetchFn: Fetch = async (input, init) => {
		calls.push([input, init]);
		return new Response(body, { status, headers: { 'Content-Type': 'application/json' } });
	};
	return { fetchFn, calls };
}

async function failure(p: Promise<unknown>): Promise<string> {
	try {
		await p;
	} catch (e) {
		expect(e).toBeInstanceOf(ApiError);
		return (e as ApiError).message;
	}
	throw new Error('resolved');
}

describe('uploadFile', () => {
	afterEach(() => vi.useRealTimers());

	it('posts the file with its type and encoded name, and returns the receipt', async () => {
		const { fetchFn, calls } = answering(201, '{"id":"41","fileName":"Shot é.png","size":3}');
		const file = new File(['png'], 'Shot é.png', { type: 'image/png' });
		expect(await uploadFile(fetchFn, file)).toEqual({ id: '41', fileName: 'Shot é.png', size: 3 });
		const [path, init] = calls[0];
		expect(path).toBe(UPLOAD_PATH);
		expect(init.method).toBe('POST');
		expect(init.body).toBe(file);
		expect(init.headers).toEqual({ 'Content-Type': 'image/png', [FILE_NAME_HEADER]: 'Shot%20%C3%A9.png', Accept: 'application/json' });
	});

	it('sends a file without a type as octet-stream', async () => {
		const { fetchFn, calls } = answering(201, '{"id":"1","fileName":"a","size":1}');
		await uploadFile(fetchFn, new File(['a'], 'a'));
		expect((calls[0][1].headers as Record<string, string>)['Content-Type']).toBe('application/octet-stream');
	});

	it("throws the API's reason, else the status", async () => {
		expect(await failure(uploadFile(answering(413, '{"error":"request body too large"}').fetchFn, new File(['a'], 'a')))).toBe(
			'request body too large'
		);
		expect(await failure(uploadFile(answering(502, '<html>').fetchFn, new File(['a'], 'a')))).toBe('HTTP 502');
		expect(await failure(uploadFile(answering(201, '{}').fetchFn, new File(['a'], 'a')))).toBe('HTTP 201');
	});

	it('says Gordon is unreachable, or did not answer in time', async () => {
		const down: Fetch = async () => {
			throw new TypeError('network');
		};
		expect(await failure(uploadFile(down, new File(['a'], 'a')))).toBe('Gordon is unreachable');
		vi.useFakeTimers();
		const stalled: Fetch = (_input, init) =>
			new Promise((_resolve, reject) => init.signal!.addEventListener('abort', () => reject(new DOMException('aborted'))));
		const p = failure(uploadFile(stalled, new File(['a'], 'a')));
		await vi.advanceTimersByTimeAsync(UPLOAD_TIMEOUT_MS);
		expect(await p).toBe(TIMEOUT_MESSAGE);
	});
});

describe('uploadProblem', () => {
	it('takes a file of 1 byte to the cap while the task has room', () => {
		expect(uploadProblem({ name: 'a', size: 1 }, 0)).toBe('');
		expect(uploadProblem({ name: 'a', size: MAX_UPLOAD_BYTES }, MAX_ATTACHMENTS - 1)).toBe('');
		expect(uploadProblem({ name: 'a', size: 0 }, 0)).toBe('a is empty');
		expect(uploadProblem({ name: 'a', size: MAX_UPLOAD_BYTES + 1 }, 0)).toBe('a is over 10 MiB');
		expect(uploadProblem({ name: 'a', size: 1 }, MAX_ATTACHMENTS)).toBe('a: a task takes at most 10 attachments');
	});
});
