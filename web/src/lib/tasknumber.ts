/** What taskNumber reads of a task. */
export interface Numbered {
	id: string;
	vikunjaId: number | null;
}

/** A task's number as the pages show it: its Vikunja task's, else (a task only Gordon holds) its Gordon id. */
export function taskNumber(t: Numbered): string {
	return `#${t.vikunjaId ?? t.id}`;
}
