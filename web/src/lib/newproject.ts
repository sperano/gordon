// The new-project form's data: what it offers, its answers as Gordon
// takes them, and the mutation that creates the onboarding task. Gordon
// checks every answer again; the checks here only save a round trip.
import { graphql, type Fetch } from './api';
import type { CreateReceipt } from './newtask';

export const OPTIONS_QUERY = `query NewProjectOptions {
  newProjectOptions { project owner visibilities licenses agentConfigs parents }
}`;

export const ONBOARD_MUTATION = `mutation OnboardProject($key: String!, $project: NewProjectInput!, $start: Boolean) {
  onboardProject(key: $key, project: $project, start: $start) { project command duplicate }
}`;

export interface NewProjectOptions {
	/** Where the onboarding task is created; null while the form is off. */
	project: string | null;
	/** The GitHub owner the repository sits under. */
	owner: string;
	visibilities: string[];
	licenses: string[];
	/** The AgentConfigs configured projects use: suggestions. */
	agentConfigs: string[];
	/** The configured projects. */
	parents: string[];
}

/** The answers being written. */
export interface ProjectDraft {
	name: string;
	/** The repository exists on GitHub and is adopted as it is. */
	existing: boolean;
	/** '' until one is picked: a new repository has no default. */
	visibility: string;
	license: string;
	description: string;
	/** '' is the name. */
	title: string;
	/** '' is a top-level project. */
	parent: string;
	/** Leave the AgentConfigs to the onboarding script (an existing
	 * repository only: it reads the repository's files). */
	detectConfigs: boolean;
	/** The suggested AgentConfigs picked, in the order they were. */
	agentConfigs: string[];
	/** Other AgentConfigs, separated by blanks or commas. */
	otherConfigs: string;
	/** Leave the CI checks to the onboarding script (an existing
	 * repository only: those of its latest pull request). */
	detectChecks: boolean;
	/** The CI checks, one a line. */
	ciChecks: string;
}

export type ProjectField = 'name' | 'visibility' | 'license' | 'description' | 'title' | 'parent' | 'agentConfigs' | 'ciChecks';

/** The API's bounds (internal/onboard). */
export const MAX_NAME = 63;
export const MAX_DESCRIPTION = 350;
export const MAX_TITLE = 100;
export const MAX_AGENT_CONFIGS = 16;
export const MAX_CI_CHECKS = 32;
export const MAX_CI_CHECK = 100;

/** A repository name the form takes, and an AgentConfig's: a lowercase
 * DNS label, since the name is the project's and its Workspace's too. */
const NAME = /^[a-z0-9]([a-z0-9-]*[a-z0-9])?$/;

export function emptyDraft(): ProjectDraft {
	return {
		name: '',
		existing: false,
		visibility: '',
		license: '',
		description: '',
		title: '',
		parent: '',
		detectConfigs: false,
		agentConfigs: [],
		otherConfigs: '',
		detectChecks: false,
		ciChecks: ''
	};
}

/** The draft after its repository became new or existing: an existing
 * one leaves its AgentConfigs and checks to the script until told
 * otherwise, a new one has nothing to detect. */
export function withExisting(draft: ProjectDraft, existing: boolean): ProjectDraft {
	return { ...draft, existing, detectConfigs: existing, detectChecks: existing };
}

/** The AgentConfigs of draft in the order they layer: the suggested ones
 * as picked, then the others as written, each once. */
export function configsOf(draft: ProjectDraft): string[] {
	const others = draft.otherConfigs.split(/[\s,]+/).filter((c) => c !== '');
	return [...new Set([...draft.agentConfigs, ...others])];
}

/** The CI checks of draft: its lines, trimmed, without the empty ones. */
export function checksOf(draft: ProjectDraft): string[] {
	return draft.ciChecks
		.split('\n')
		.map((c) => c.trim())
		.filter((c) => c !== '');
}

/** The draft with config picked or not, keeping the order of the picks. */
export function toggleConfig(draft: ProjectDraft, config: string): ProjectDraft {
	const agentConfigs = draft.agentConfigs.includes(config)
		? draft.agentConfigs.filter((c) => c !== config)
		: [...draft.agentConfigs, config];
	return { ...draft, agentConfigs };
}

/** The mutation's answers for draft. An existing repository gives no
 * visibility, license or description (they are GitHub's), and a list
 * left to the script is null. */
export function inputOf(draft: ProjectDraft): Record<string, unknown> {
	const input: Record<string, unknown> = { name: draft.name.trim(), existing: draft.existing };
	if (!draft.existing) {
		input.visibility = draft.visibility;
		input.license = draft.license;
		input.description = draft.description.trim();
	}
	if (draft.title.trim() !== '') {
		input.title = draft.title.trim();
	}
	if (draft.parent !== '') {
		input.parent = draft.parent;
	}
	input.agentConfigs = draft.existing && draft.detectConfigs ? null : configsOf(draft);
	input.ciChecks = draft.existing && draft.detectChecks ? null : checksOf(draft);
	return input;
}

function plural(n: number, one: string, many: string): string {
	return n === 1 ? one : many;
}

/** What the form can tell is wrong before sending, by field. */
export function draftProblems(draft: ProjectDraft, options: NewProjectOptions): Partial<Record<ProjectField, string>> {
	const problems: Partial<Record<ProjectField, string>> = {};
	const name = draft.name.trim();
	if (name.length > MAX_NAME || !NAME.test(name)) {
		problems.name = `Give a name of 1 to ${MAX_NAME} characters of a-z, 0-9 and -, starting and ending with a letter or digit.`;
	} else if (options.parents.includes(name)) {
		problems.name = `${name} is already a project.`;
	}
	if (!draft.existing) {
		if (!options.visibilities.includes(draft.visibility)) {
			problems.visibility = 'Pick a visibility: a new repository has no default.';
		}
		if (!options.licenses.includes(draft.license)) {
			problems.license = 'Pick a license: a new repository has no default.';
		}
		if ([...draft.description.trim()].length > MAX_DESCRIPTION) {
			problems.description = `Keep the description to ${MAX_DESCRIPTION} characters.`;
		}
	}
	if ([...draft.title.trim()].length > MAX_TITLE) {
		problems.title = `Keep the title to ${MAX_TITLE} characters.`;
	}
	if (draft.parent !== '' && draft.parent === name) {
		problems.parent = 'A project is not its own parent.';
	}
	if (!(draft.existing && draft.detectConfigs)) {
		const configs = configsOf(draft);
		const bad = configs.filter((c) => c.length > MAX_NAME || !NAME.test(c));
		if (bad.length > 0) {
			problems.agentConfigs = `${bad.join(', ')} ${plural(bad.length, 'is not an AgentConfig name', 'are not AgentConfig names')} (a-z, 0-9 and -).`;
		} else if (configs.length > MAX_AGENT_CONFIGS) {
			problems.agentConfigs = `Name at most ${MAX_AGENT_CONFIGS} AgentConfigs.`;
		}
	}
	if (!(draft.existing && draft.detectChecks)) {
		const checks = checksOf(draft);
		if (checks.length > MAX_CI_CHECKS) {
			problems.ciChecks = `Name at most ${MAX_CI_CHECKS} checks.`;
		} else if (checks.some((c) => [...c].length > MAX_CI_CHECK)) {
			problems.ciChecks = `Keep each check's name to ${MAX_CI_CHECK} characters.`;
		} else if (new Set(checks).size !== checks.length) {
			problems.ciChecks = 'A check is named twice.';
		}
	}
	return problems;
}

/** The API names the answer it refuses by its stored name. */
const REFUSED: [string, ProjectField][] = [
	['name', 'name'],
	['visibility', 'visibility'],
	['license', 'license'],
	['description', 'description'],
	['title', 'title'],
	['parent', 'parent'],
	['agent_configs', 'agentConfigs'],
	['ci_checks', 'ciChecks']
];

/** What starts the API's refusal of an answer. */
const REFUSAL_PREFIX = 'invalid new project: ';

/** The field a failed send's message refuses, and the message without
 * its prefix; null for a failure that is no answer's. */
export function refusedField(message: string): { field: ProjectField; text: string } | null {
	if (!message.startsWith(REFUSAL_PREFIX)) {
		return null;
	}
	const text = message.slice(REFUSAL_PREFIX.length);
	const found = REFUSED.find(([name]) => text.startsWith(`${name} `));
	return found ? { field: found[1], text } : null;
}

export async function loadOptions(fetchFn: Fetch): Promise<NewProjectOptions> {
	return (await graphql<{ newProjectOptions: NewProjectOptions }>(fetchFn, OPTIONS_QUERY)).newProjectOptions;
}

/** Creates the onboarding task of draft under key; start starts its
 * agent once the task exists. */
export async function onboardProject(fetchFn: Fetch, draft: ProjectDraft, key: string, start: boolean): Promise<CreateReceipt> {
	const data = await graphql<{ onboardProject: CreateReceipt }>(fetchFn, ONBOARD_MUTATION, {
		key,
		project: inputOf(draft),
		start
	});
	return data.onboardProject;
}

/** What tells the owner the onboarding is on its way, and what is left
 * to them. */
export function onboardedMessage(repository: string, project: string, start: boolean, duplicate: boolean): string {
	if (duplicate) {
		return `Gordon already had the onboarding of ${repository} from an earlier attempt: anything changed since was not sent.`;
	}
	const then = start
		? 'its agent starts once Gordon has created it'
		: 'it waits in the backlog until you start it, and its agent starts then';
	return `The task “Onboard ${repository}” is on its way to ${project}: ${then}. The agent opens the declaration pull request; merge it and the deployment's onboard runner creates the project.`;
}

/** What the new-project form reads and sends (the web API through fetch). */
export interface NewProjectApi {
	options(): Promise<NewProjectOptions>;
	onboard(draft: ProjectDraft, key: string, start: boolean): Promise<CreateReceipt>;
}

export function newProjectApi(fetchFn: Fetch): NewProjectApi {
	return {
		options: () => loadOptions(fetchFn),
		onboard: (draft, key, start) => onboardProject(fetchFn, draft, key, start)
	};
}
