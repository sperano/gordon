// Files attached in the web app: each file is stored as it is added
// (POST /api/uploads), for a new task before it exists; createTask, or
// attachUploads for an existing task, then names the stored uploads by id.
import { ApiError, TIMEOUT_MESSAGE, type Fetch } from './api';

export const UPLOAD_PATH = '/api/uploads';

/** The header naming the file, percent-encoded; it is also what keeps
 * another site from storing an upload. */
export const FILE_NAME_HEADER = 'X-Gordon-File-Name';

/** The largest file the API stores (store.MaxUploadBytes). */
export const MAX_UPLOAD_BYTES = 10 * 1024 * 1024;

/** The most files one createTask or attachUploads takes (event.MaxNewTaskAttachments). */
export const MAX_ATTACHMENTS = 10;

/** How long one upload may take before it is abandoned. */
export const UPLOAD_TIMEOUT_MS = 60_000;

/** A stored upload, as the API answers it. */
export interface UploadReceipt {
	id: string;
	fileName: string;
	size: number;
}

/** Why file cannot be attached beside count others; '' when it can. */
export function uploadProblem(file: Pick<File, 'name' | 'size'>, count: number): string {
	if (count >= MAX_ATTACHMENTS) {
		return `${file.name}: a task takes at most ${MAX_ATTACHMENTS} attachments`;
	}
	if (file.size === 0) {
		return `${file.name} is empty`;
	}
	if (file.size > MAX_UPLOAD_BYTES) {
		return `${file.name} is over ${MAX_UPLOAD_BYTES / (1024 * 1024)} MiB`;
	}
	return '';
}

/** Stores file; throws ApiError with the API's reason, or when it does
 * not answer within UPLOAD_TIMEOUT_MS. */
export async function uploadFile(fetchFn: Fetch, file: File): Promise<UploadReceipt> {
	const abort = new AbortController();
	const timer = setTimeout(() => abort.abort(), UPLOAD_TIMEOUT_MS);
	try {
		let res: Response;
		try {
			res = await fetchFn(UPLOAD_PATH, {
				method: 'POST',
				headers: {
					'Content-Type': file.type || 'application/octet-stream',
					[FILE_NAME_HEADER]: encodeURIComponent(file.name),
					Accept: 'application/json'
				},
				body: file,
				signal: abort.signal
			});
		} catch {
			throw new ApiError(abort.signal.aborted ? TIMEOUT_MESSAGE : 'Gordon is unreachable');
		}
		const answer = (await res.json().catch(() => undefined)) as (UploadReceipt & { error?: string }) | undefined;
		if (!res.ok || !answer?.id) {
			throw new ApiError(answer?.error || `HTTP ${res.status}`);
		}
		return { id: answer.id, fileName: answer.fileName, size: answer.size };
	} finally {
		clearTimeout(timer);
	}
}
