// The new-project form for the tests: what Gordon offers, a filled
// draft and an API whose calls are recorded.
import { vi } from 'vitest';
import { emptyDraft, type NewProjectApi, type NewProjectOptions, type ProjectDraft } from './newproject';

export const OPTIONS: NewProjectOptions = {
	project: 'hollingsworth',
	owner: 'sperano',
	visibilities: ['private', 'public'],
	licenses: ['gpl-3.0', 'mit', 'apache-2.0', 'none'],
	agentConfigs: ['go-service', 'homelab', 'rust', 'web'],
	parents: ['hollingsworth', 'gordon']
};

/** A new private repository, courge, with nothing else set. */
export function draft(over: Partial<ProjectDraft> = {}): ProjectDraft {
	return { ...emptyDraft(), name: 'courge', visibility: 'private', license: 'none', ...over };
}

export function fakeApi(options: NewProjectOptions = OPTIONS) {
	const sent: { draft: ProjectDraft; key: string; start: boolean }[] = [];
	const api: NewProjectApi = {
		options: vi.fn(async () => options),
		onboard: vi.fn(async (d, key, start) => {
			sent.push({ draft: d, key, start });
			return { project: options.project ?? '', command: 'create-task', duplicate: false };
		})
	};
	return { api, sent };
}
