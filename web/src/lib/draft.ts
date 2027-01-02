// The task's draft, as the stepper's Draft step opens it to read: the
// title and description the task held before its approved plan replaced
// them (the approval's original ones, recorded once the plan was
// applied), or, until a plan is applied, the task's own.
import type { DescriptionFormat } from './description';
import type { PlanApproval } from './plan';

/** The task as the owner wrote it. */
export interface Draft {
	title: string;
	description: string | null;
	format: DescriptionFormat;
	/** The plan revision whose title and brief replaced it; null while the task still holds it. */
	replacedBy: number | null;
}

/** The task's own title and description, as the page reads them now. */
export interface CurrentIdea {
	title: string;
	description: string | null;
	format: DescriptionFormat;
}

/** The draft: an applied approval's original title and description, else the task's current ones. */
export function draftOf(
	current: CurrentIdea,
	approval: Pick<PlanApproval, 'revision' | 'originalTitle' | 'originalDescription' | 'originalDescriptionFormat'> | null
): Draft {
	if (!approval || approval.originalTitle === null) {
		return { ...current, replacedBy: null };
	}
	return {
		title: approval.originalTitle,
		description: approval.originalDescription,
		format: approval.originalDescriptionFormat ?? current.format,
		replacedBy: approval.revision
	};
}
