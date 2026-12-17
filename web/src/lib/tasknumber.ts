/** What taskNumber reads of a task. */
export interface Numbered {
	id: string;
}

/** A task's number as the pages show it: its Gordon id. */
export function taskNumber(t: Numbered): string {
	return `#${t.id}`;
}
