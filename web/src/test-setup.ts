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

// Nor scrollIntoView, which the run inspector's event list calls to show the selected row.
if (!('scrollIntoView' in Element.prototype)) {
	Object.defineProperty(Element.prototype, 'scrollIntoView', { configurable: true, writable: true, value() {} });
}
