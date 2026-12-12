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

// jsdom has no Web Animations API. Svelte's transitions use it to keep an
// outgoing element mounted until its animation finishes.
class TimedAnimation {
	currentTime: CSSNumberish | null = 0;
	playState: AnimationPlayState = 'running';
	effect: AnimationEffect | null = null;
	private timer: ReturnType<typeof setTimeout> | undefined;
	private finish: ((event: Event) => void) | null = null;

	constructor(private readonly duration: number) {}

	get onfinish() {
		return this.finish;
	}

	set onfinish(finish: ((event: Event) => void) | null) {
		this.finish = finish;
		if (finish) {
			this.timer = setTimeout(() => {
				this.currentTime = this.duration;
				this.playState = 'finished';
				finish(new Event('finish'));
			}, this.duration);
		}
	}

	cancel(): void {
		clearTimeout(this.timer);
		this.playState = 'idle';
	}
}

if (!('animate' in Element.prototype)) {
	Object.defineProperty(Element.prototype, 'animate', {
		configurable: true,
		writable: true,
		value(_frames: Keyframe[] | PropertyIndexedKeyframes | null, options?: number | KeyframeAnimationOptions): Animation {
			const duration = typeof options === 'number' ? options : Number(options?.duration ?? 0);
			return new TimedAnimation(duration) as unknown as Animation;
		}
	});
}

// Nor scrollIntoView, which the run inspector's event list calls to show the selected row.
if (!('scrollIntoView' in Element.prototype)) {
	Object.defineProperty(Element.prototype, 'scrollIntoView', { configurable: true, writable: true, value() {} });
}
