<script lang="ts">
	// A minted token as a QR code, dark on light in either theme: the iOS
	// client's sign-in screen scans it.
	import { qrDrawing } from './qr';

	interface Props {
		/** The token's secret. */
		secret: string;
		/** The token's name, for the image's label. */
		name: string;
	}

	let { secret, name }: Props = $props();

	const drawing = $derived(qrDrawing(secret));
</script>

<svg
	class="qr"
	role="img"
	aria-label={`QR code of the token for ${name}`}
	viewBox={`0 0 ${drawing.size} ${drawing.size}`}
	shape-rendering="crispEdges"
>
	<rect class="light" width={drawing.size} height={drawing.size} />
	<path class="dark" d={drawing.path} />
</svg>

<style>
	.qr {
		display: block;
		width: min(100%, 14rem);
		height: auto;
		border-radius: var(--radius-sm);
	}
	.light {
		fill: var(--color-qr-light);
	}
	.dark {
		fill: var(--color-qr-dark);
	}
</style>
