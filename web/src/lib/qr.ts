// A token drawn as a QR code, for a phone to scan instead of typing it.
import { encode } from 'uqr';

/** Light modules around the code that a scanner needs to find it (the
 * QR specification's quiet zone). */
export const QUIET_ZONE = 4;

/** Error correction M: a code that still reads with 15% of it unreadable
 * (glare on a screen), small enough for a token. */
const ECC = 'M';

/** A QR code as one SVG path of its dark modules, in a square of size
 * modules (the quiet zone included). */
export interface QrDrawing {
	size: number;
	path: string;
}

/** The SVG path of a module grid's dark modules (true), one subpath per
 * horizontal run of them, in a unit per module. */
export function modulesPath(modules: readonly (readonly boolean[])[]): string {
	const runs: string[] = [];
	modules.forEach((row, y) => {
		let x = 0;
		while (x < row.length) {
			if (!row[x]) {
				x++;
				continue;
			}
			const start = x;
			while (x < row.length && row[x]) {
				x++;
			}
			const n = x - start;
			runs.push(`M${start} ${y}h${n}v1h-${n}z`);
		}
	});
	return runs.join('');
}

/** text as a QR code, its quiet zone included. */
export function qrDrawing(text: string): QrDrawing {
	const qr = encode(text, { ecc: ECC, border: QUIET_ZONE });
	return { size: qr.size, path: modulesPath(qr.data) };
}
