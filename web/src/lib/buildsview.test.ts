import { describe, expect, it } from 'vitest';
import { build, queue } from './builds.fixture';
import {
	artifactText,
	attemptText,
	buildHref,
	buildTarget,
	builderTone,
	dueText,
	durationText,
	failureText,
	finishedLabel,
	formatSpan,
	mergedText,
	momentOf,
	momentText,
	orderQueues,
	parseResult,
	platformLabel,
	queueKey,
	reasonText,
	requestText,
	shortSha,
	stateTone,
	workersText
} from './buildsview';

const NOW = Date.parse('2026-12-09T12:00:00Z');
const SECOND = 1000;
const MINUTE = 60 * SECOND;
const HOUR = 60 * MINUTE;
const DAY = 24 * HOUR;

describe('formatSpan', () => {
	it.each([
		[-5 * SECOND, '0s'],
		[59 * SECOND, '59s'],
		[MINUTE, '1m'],
		[59 * MINUTE + 59 * SECOND, '59m'],
		[HOUR, '1h'],
		[DAY + HOUR, '1d']
	])('writes %i ms as %s', (ms, text) => {
		expect(formatSpan(ms)).toBe(text);
	});
});

describe('orderQueues', () => {
	it("puts active queues first and keeps the store's order otherwise", () => {
		const idleA = queue({ image: 'a' });
		const running = queue({ image: 'b', running: build() });
		const idleC = queue({ image: 'c' });
		const pending = queue({ image: 'd', pending: [build({ state: 'queued' })] });
		expect(orderQueues([idleA, running, idleC, pending]).map((q) => q.image)).toEqual(['b', 'd', 'a', 'c']);
	});

	it('keys a queue by image and environment', () => {
		expect(queueKey(queue({ image: 'a', environment: 'b' }))).not.toBe(queueKey(queue({ image: 'a\u0000b', environment: '' })));
		expect(queueKey(queue({ image: 'a', environment: 'b' }))).toBe('a\u0000b');
	});
});

describe('short forms', () => {
	it('shortens a SHA to seven characters', () => {
		expect(shortSha('0123456789abcdef')).toBe('0123456');
	});

	it('writes the request as source and requester', () => {
		expect(requestText({ source: 'push', requestedBy: 'github:eric' })).toBe('push · github:eric');
		expect(requestText({ source: 'api', requestedBy: '' })).toBe('api');
	});

	it.each([
		['linux/arm64', 'arm64'],
		['windows/amd64', 'windows/amd64']
	])('labels the platform %s %s', (platform, label) => {
		expect(platformLabel(platform)).toBe(label);
	});

	it('counts workers', () => {
		expect([0, 1, 2].map(workersText)).toEqual(['0 workers', '1 worker', '2 workers']);
	});

	it('says the attempt only for a retry', () => {
		expect(attemptText({ attempt: 1 })).toBe('');
		expect(attemptText({ attempt: 3 })).toBe('attempt 3');
	});

	it('counts merged requests', () => {
		expect(mergedText({ mergedIds: [] })).toBe('');
		expect(mergedText({ mergedIds: ['a', 'b'] })).toBe('+2 merged');
	});
});

describe('tones', () => {
	it.each([
		['healthy', 'success'],
		['refused', 'attention'],
		['unreachable', 'danger'],
		['melted', 'attention']
	])('gives the builder state %s the tone %s', (state, tone) => {
		expect(builderTone({ state })).toBe(tone);
	});

	it.each([
		['queued', null, 'info'],
		['waiting', null, 'warning'],
		['running', null, 'running'],
		['succeeded', null, 'success'],
		['succeeded', '{"status":"already-pinned"}', 'success'],
		['failed', null, 'danger'],
		['superseded', null, 'neutral'],
		['cancelled', null, 'neutral'],
		['deferred', null, 'attention'],
		['exploded', null, 'attention']
	])('gives the build state %s (result %s) the tone %s', (state, result, tone) => {
		expect(stateTone({ state, result })).toBe(tone);
	});
});

describe('parseResult', () => {
	it('reads the fields the page shows', () => {
		expect(
			parseResult('{"status":"published","step":"push","error":"denied","pinPullRequest":"https://github.com/o/r/pull/7","other":1}')
		).toEqual({
			status: 'published',
			step: 'push',
			error: 'denied',
			pinPullRequest: 'https://github.com/o/r/pull/7',
			testflightBuild: ''
		});
	});

	it.each([null, '', 'not json', '[1]', '"text"', 'null'])('reads %o as no result', (result) => {
		expect(parseResult(result)).toEqual({ status: '', step: '', error: '', pinPullRequest: '', testflightBuild: '' });
	});

	it.each(['javascript:alert(1)', 'not a url', '42'])('drops the pin link %s', (link) => {
		expect(parseResult(JSON.stringify({ status: 7, pinPullRequest: link === '42' ? 42 : link }))).toEqual({
			status: '',
			step: '',
			error: '',
			pinPullRequest: '',
			testflightBuild: ''
		});
	});

	it.each([
		['"10003"', '10003'],
		['10003', '10003'],
		['0', '0'],
		['-1', ''],
		['1.5', ''],
		['"10003a"', ''],
		['""', ''],
		['true', '']
	])('reads the TestFlight build number %s as %o', (value, want) => {
		expect(parseResult(`{"status":"succeeded","testflightBuild":${value}}`).testflightBuild).toBe(want);
	});

	it("labels a succeeded build already pinned by the runner's status", () => {
		expect(finishedLabel({ state: 'succeeded', result: '{"status":"already-pinned"}' })).toBe('already-pinned');
		expect(finishedLabel({ state: 'failed', result: '{"status":"already-pinned"}' })).toBe('failed');
		expect(finishedLabel({ state: 'succeeded', result: '{"status":"published"}' })).toBe('succeeded');
	});
});

describe('ages and facts', () => {
	it('says when a build is due, only while it is ahead', () => {
		expect(dueText({ notBefore: '2026-12-09T12:03:00Z' }, NOW)).toBe('due in 3m');
		expect(dueText({ notBefore: '2026-12-09T11:59:00Z' }, NOW)).toBe('');
		expect(dueText({ notBefore: null }, NOW)).toBe('');
	});

	it('writes the times in a reason for the reader, with the span while ahead', () => {
		expect(reasonText('quiet window until 2026-12-09T15:30:49Z', NOW)).toBe(
			'quiet window until Dec 9, 2026, 15:30 UTC (in 3h)'
		);
		expect(reasonText('held from 2026-12-09T11:00:00.5+01:00 to 2026-12-09T12:00:30Z', NOW)).toBe(
			'held from Dec 9, 2026, 10:00 UTC to Dec 9, 2026, 12:00 UTC (in 30s)'
		);
		expect(reasonText('quiet window until 2026-12-09T15:30Z', NOW)).toBe(
			'quiet window until Dec 9, 2026, 15:30 UTC (in 3h)'
		);
		expect(reasonText('quiet window until 2026-12-09T12:00:00Z', NOW)).toBe('quiet window until Dec 9, 2026, 12:00 UTC');
		expect(reasonText('missing required checks: ci', NOW)).toBe('missing required checks: ci');
		expect(reasonText('pinned on 2026-12-09', NOW)).toBe('pinned on 2026-12-09');
	});

	it('says how long a build took, only when it started and finished', () => {
		expect(durationText({ startedAt: '2026-12-09T11:00:00Z', finishedAt: '2026-12-09T11:09:30Z' })).toBe('took 9m');
		expect(durationText({ startedAt: null, finishedAt: '2026-12-09T11:09:30Z' })).toBe('');
		expect(durationText({ startedAt: '2026-12-09T11:00:00Z', finishedAt: null })).toBe('');
	});

	it.each([
		[{ state: 'failed', reason: 'r', result: '{"step":"push","error":"denied"}' }, 'push: denied'],
		[{ state: 'failed', reason: 'r', result: '{"error":"denied"}' }, 'denied'],
		[{ state: 'failed', reason: 'timed out', result: null }, 'timed out'],
		[{ state: 'failed', reason: null, result: null }, ''],
		[{ state: 'succeeded', reason: 'r', result: '{"error":"x"}' }, '']
	])('writes the failure of %o as %s', (b, text) => {
		expect(failureText(b)).toBe(text);
	});

	it('ages a build from its end, else its start, else its request', () => {
		const queued = { createdAt: '2026-12-09T11:50:00Z', startedAt: null, finishedAt: null };
		expect(momentText(momentOf(queued), NOW)).toBe('queued 10m ago');
		expect(momentText(momentOf({ ...queued, startedAt: '2026-12-09T10:00:00Z' }), NOW)).toBe('started 2h ago');
		expect(momentOf({ ...queued, startedAt: '2026-12-09T10:00:00Z', finishedAt: '2026-12-09T11:00:00Z' })).toEqual({
			label: 'finished',
			at: '2026-12-09T11:00:00Z'
		});
	});
});

describe('buildHref and buildTarget', () => {
	it('link a build on the builds page and read its id back', () => {
		expect(buildHref('push-0123456789ab-a1b2c3')).toBe('/builds#build-push-0123456789ab-a1b2c3');
		expect(buildTarget('#build-push-0123456789ab-a1b2c3')).toBe('push-0123456789ab-a1b2c3');
		expect(buildHref('a b/c')).toBe('/builds#build-a%20b%2Fc');
		expect(buildTarget(new URL(buildHref('a b/c'), 'https://gordon.test').hash)).toBe('a b/c');
	});

	it.each(['', '#', '#build-', '#other-1', '#build-%E0%A4%A'])('names no build for the hash %j', (hash) => {
		expect(buildTarget(hash)).toBeUndefined();
	});
});

describe('artifactText', () => {
	it('names a TestFlight upload, with its build number once known', () => {
		expect(artifactText({ artifact: 'testflight', result: null })).toBe('TestFlight');
		expect(artifactText({ artifact: 'testflight', result: '{"status":"succeeded","testflightBuild":"10003"}' })).toBe(
			'TestFlight build 10003'
		);
	});

	it('says nothing of an image', () => {
		expect(artifactText({ artifact: 'image', result: '{"testflightBuild":"10003"}' })).toBe('');
	});
});
