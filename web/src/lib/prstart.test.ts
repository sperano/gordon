import { describe, expect, it } from 'vitest';
import { prStartRun } from './prstart';
import { entry } from './thread.fixture';

// internal/notice/testdata/github_texts.json's start notices.
const CONFLICT =
	"MAIN MOVED ON US. TIME TO CATCH UP!\n\nTHIS PULL REQUEST HAS MERGE CONFLICTS WITH ITS BASE BRANCH. A KELOS AGENT IS WORKING ON RESOLVING THEM.\n\n| | |\n|---|---|\n| MODEL | `m` |\n| KELOS TASK | `pr-conflict-0123abcd-7-89abcdef-01234567` |\n\nCOFFEE TIME! REPORT TO FOLLOW.";
const FULL =
	"BACK ON THE CASE! ANOTHER ROUND COMING UP!\n\n| | |\n|---|---|\n| MODEL | `claude-opus-5-5` |\n| EFFORT | `high` |\n| KELOS TASK | `pr-followup-gordon-12-r345` |\n\n[gordon](https://gordon.example/tasks/41)\n\nCOFFEE TIME! REPORT TO FOLLOW.";

const github = (body: string, kind = 'agent_reply') => entry(1, { source: 'github', kind, author: 'gordon-cole-ai[bot]', body });

describe('prStartRun', () => {
	it("names the run of Gordon's conflict and follow-up start notices", () => {
		expect(prStartRun(github(CONFLICT))).toBe('pr-conflict-0123abcd-7-89abcdef-01234567');
		expect(prStartRun(github(FULL))).toBe('pr-followup-gordon-12-r345');
	});

	it("reads a notice posted with the owner's token and one with CRLF line ends", () => {
		expect(prStartRun(github(FULL, 'owner_message'))).toBe('pr-followup-gordon-12-r345');
		expect(prStartRun(github(CONFLICT.replaceAll('\n', '\r\n') + '\r\n'))).toBe('pr-conflict-0123abcd-7-89abcdef-01234567');
	});

	it('names nothing for another source or kind', () => {
		expect(prStartRun(entry(1, { source: 'vikunja', kind: 'agent_reply', body: FULL }))).toBeNull();
		expect(prStartRun(entry(1, { source: 'gordon', kind: 'notice', body: FULL }))).toBeNull();
		expect(prStartRun(github(FULL, 'comment'))).toBeNull();
		expect(prStartRun(github(FULL, 'review_verdict'))).toBeNull();
	});

	it('names nothing without the closing line or the KELOS TASK row', () => {
		expect(prStartRun(github(FULL.replace('COFFEE TIME! REPORT TO FOLLOW.', 'DONE.')))).toBeNull();
		expect(prStartRun(github(FULL + '\n\nMORE.'))).toBeNull();
		expect(prStartRun(github(FULL.replace('| KELOS TASK | `pr-followup-gordon-12-r345` |\n', '')))).toBeNull();
		expect(prStartRun(github('quoting `| KELOS TASK | x |`\n\nCOFFEE TIME! REPORT TO FOLLOW.'))).toBeNull();
	});
});
