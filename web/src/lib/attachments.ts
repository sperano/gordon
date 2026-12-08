// How the sidebar describes an attachment the import copied.
import { formatBytes } from '../run/lib/format';
import type { Attachment } from './thread';

/** Why an attachment's content is not stored, as the page says it. */
const MISSING_REASONS: Record<string, string> = {
	too_large: 'too large',
	not_found: 'no longer in Vikunja'
};

/** The size of attachment a, and the reason its content is missing when it is. */
export function attachmentNote(a: Pick<Attachment, 'size' | 'url' | 'missing'>): string {
	const size = formatBytes(a.size);
	if (a.url !== null) {
		return size;
	}
	const reason = a.missing === null ? 'not stored' : (MISSING_REASONS[a.missing] ?? a.missing);
	return `${size} · ${reason}`;
}
