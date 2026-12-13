import { boardHref } from './board';
import { isRgbColor, type PROJECT_COLORS } from './settings';

type ProjectColor = (typeof PROJECT_COLORS)[number];

const PROJECT_COLOR_TOKENS: Record<ProjectColor, string> = {
	violet: 'var(--color-parent-1)',
	teal: 'var(--color-parent-2)',
	orange: 'var(--color-parent-3)',
	pink: 'var(--color-parent-4)',
	blue: 'var(--color-parent-5)',
	green: 'var(--color-parent-6)'
};

/** The CSS color for a project's page rail; empty means no rail. */
export function projectRailColor(color: string): string {
	if (isRgbColor(color)) {
		return color;
	}
	return PROJECT_COLOR_TOKENS[color as ProjectColor] ?? '';
}

export { boardHref as projectHref };
