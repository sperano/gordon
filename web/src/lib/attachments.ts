// The task page's attachments: how the sidebar describes one, and the
// files the owner attaches to an existing task (each stored as an upload,
// POST /api/uploads, then copied into the task's attachments at once by
// attachUploads).
import { graphql, type Fetch } from './api';
import { formatBytes } from '../run/lib/format';
import { ATTACHMENT_FIELDS, type Attachment } from './thread';
import { uploadFile, type UploadReceipt } from './uploads';

export const ATTACH_MUTATION = `mutation AttachUploads($id: ID!, $uploads: [ID!]!) {
  attachUploads(id: $id, uploads: $uploads) { ${ATTACHMENT_FIELDS} }
}`;

/** What attaching files to a task sends (the web API through fetch). */
export interface AttachApi {
	/** Stores a file as an upload. */
	upload(file: File): Promise<UploadReceipt>;
	/** Copies the uploads into the task's attachments; answers them as stored. */
	attach(task: string, uploads: string[]): Promise<Attachment[]>;
}

export function attachApi(fetchFn: Fetch): AttachApi {
	return {
		upload: (file) => uploadFile(fetchFn, file),
		attach: async (task, uploads) =>
			(await graphql<{ attachUploads: Attachment[] }>(fetchFn, ATTACH_MUTATION, { id: task, uploads })).attachUploads
	};
}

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
