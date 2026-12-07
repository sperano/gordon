// Reading a page again while it is visible: every ms, skipped while the
// tab is hidden, and at once when it is shown again (the board's and the
// parent page's rhythm).

/** Calls read now, then every ms while the document is visible; returns the stop. */
export function poll(read: () => void, ms: number): () => void {
	read();
	const timer = setInterval(() => {
		if (document.visibilityState !== 'hidden') {
			read();
		}
	}, ms);
	const onVisible = () => {
		if (document.visibilityState === 'visible') {
			read();
		}
	};
	document.addEventListener('visibilitychange', onVisible);
	return () => {
		clearInterval(timer);
		document.removeEventListener('visibilitychange', onVisible);
	};
}
