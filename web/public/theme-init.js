// Applies the stored theme choice before the first paint, so a page with
// light or dark picked never flashes the system's scheme. Loaded by
// index.html in <head> as a plain script (no inline script: the Content
// Security Policy allows only 'self'). Same key and values as
// src/lib/theme.ts.
(function () {
	try {
		var theme = window.localStorage.getItem('gordon.theme');
		if (theme === 'light' || theme === 'dark') {
			document.documentElement.dataset.theme = theme;
		}
	} catch (e) {
		// Storage disabled: the system decides.
	}
})();
