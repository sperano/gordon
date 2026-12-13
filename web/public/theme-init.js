// Applies the stored theme and palette choices before the first paint, so
// a page with light or dark or a palette picked never flashes the system's
// scheme or the default colours. Loaded by index.html in <head> as a plain
// script (no inline script: the Content Security Policy allows only
// 'self'). Same keys and values as src/lib/theme.ts and src/lib/palette.ts.
(function () {
	var PALETTES = ['red', 'orange', 'green', 'teal', 'purple', 'pink'];
	try {
		var theme = window.localStorage.getItem('gordon.theme');
		if (theme === 'light' || theme === 'dark') {
			document.documentElement.dataset.theme = theme;
		}
		var palette = window.localStorage.getItem('gordon.palette');
		if (palette !== null && PALETTES.indexOf(palette) >= 0) {
			document.documentElement.dataset.palette = palette;
		}
	} catch (e) {
		// Storage disabled: the system decides, in the default colours.
	}
})();
