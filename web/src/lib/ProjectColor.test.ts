import { render } from '@testing-library/svelte';
import { describe, expect, it } from 'vitest';
import ProjectColor from './ProjectColor.svelte';
import { PROJECT_COLORS } from './settings';

describe('ProjectColor', () => {
	it('renders nothing for an uncolored project', () => {
		const { container } = render(ProjectColor, { color: '' });
		expect(container.querySelector('.swatch')).toBeNull();
	});

	it.each(PROJECT_COLORS)('renders the %s palette swatch', (color) => {
		const { container } = render(ProjectColor, { color });
		const swatch = container.querySelector('.swatch');
		expect(swatch?.classList.contains(color)).toBe(true);
	});

	it('paints an RGB color on a classless swatch', () => {
		const { container } = render(ProjectColor, { color: '#123abc' });
		const swatch = container.querySelector<HTMLElement>('.swatch');
		expect(swatch?.style.background).toBe('rgb(18, 58, 188)');
		expect([...(swatch?.classList ?? [])].filter((c) => !c.startsWith('svelte-'))).toEqual(['swatch']);
	});
});
