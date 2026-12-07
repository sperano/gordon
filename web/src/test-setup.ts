// jsdom has no layout, hence no ResizeObserver or IntersectionObserver: the
// run conversation (src/run) observes both. These stand-ins observe
// nothing and never call back, as in a page nothing on screen changes size.
class InertObserver {
	observe(): void {}
	unobserve(): void {}
	disconnect(): void {}
	takeRecords(): [] {
		return [];
	}
}

for (const name of ['ResizeObserver', 'IntersectionObserver'] as const) {
	if (!(name in globalThis)) {
		Object.defineProperty(globalThis, name, { configurable: true, writable: true, value: InertObserver });
	}
}
