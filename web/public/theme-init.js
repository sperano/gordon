// Applies the stored theme and palette choices before the first paint, so
// a page with light or dark or a palette picked never flashes the system's
// scheme or the default colors. Loaded by index.html in <head> as a plain
// script (no inline script: the Content Security Policy allows only
// 'self'). Same keys and values as src/lib/theme.ts and src/lib/palette.ts:
// a stored 'random' draws one of the seven palettes (blue, the default,
// included) on every page load.
(function () {
	var DEFAULT_PALETTE = 'blue';
	var PALETTES = [DEFAULT_PALETTE, 'red', 'orange', 'green', 'teal', 'purple', 'pink'];
	var RANDOM_PALETTE = 'random';
	try {
		var theme = window.localStorage.getItem('gordon.theme');
		if (theme === 'light' || theme === 'dark') {
			document.documentElement.dataset.theme = theme;
		}
		var palette = window.localStorage.getItem('gordon.palette');
		if (palette === RANDOM_PALETTE) {
			palette = PALETTES[Math.min(Math.floor(Math.random() * PALETTES.length), PALETTES.length - 1)];
		}
		if (palette !== null && palette !== DEFAULT_PALETTE && PALETTES.indexOf(palette) >= 0) {
			document.documentElement.dataset.palette = palette;
		}
	} catch (e) {
		// Storage disabled: the system decides, in the default colors.
	}
})();
