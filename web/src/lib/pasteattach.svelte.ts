// Files pasted into a task's text field (the description editor, the
// reply box): each is attached to the task at once (an upload, then
// attachUploads), and each image is named where it was pasted, by its
// attachment (descriptionimages), once attached. Until then a placeholder
// holds its place, so the text can be edited meanwhile.
import type { AttachApi } from './attachments';
import { attachmentImage, insertImage, pendingImage, settleImage } from './descriptionimages';
import { failure } from './newtask';
import { uploadProblem } from './uploads';

/** Where pasted files are attached: the task, the API, and what to do once one may be. */
export interface PasteTarget {
	task: string;
	api: AttachApi;
	/** How many attachments the task holds: a pasted file is counted beside them and the files being attached (uploadProblem). */
	attached: number;
	/** Called once an upload was stored, whether or not the attach answered: the attachments are read again. */
	onattached?: () => void;
}

/** The field the pasted files are named in. */
export interface PasteField {
	text: () => string;
	settext: (text: string) => void;
	/** Why a pasted file was refused or not attached; undefined when a paste starts. */
	onproblem: (problem: string | undefined) => void;
}

export class PastedFiles {
	/** How many pasted files are being attached, or wait to be. */
	pasting = $state(0);
	/** Tells the placeholders of pasted images apart. */
	#next = 0;
	readonly #field: PasteField;

	constructor(field: PasteField) {
		this.#field = field;
	}

	/** Attaches the files pasted in e to target, one after the other;
	 * a paste of no file is left to the field, as text. A placeholder gone
	 * from the text (edited away, the field cleared) names nothing: the
	 * file stays attached. */
	async paste(e: ClipboardEvent & { currentTarget: HTMLTextAreaElement }, target: PasteTarget | undefined) {
		const files = [...(e.clipboardData?.files ?? [])];
		if (!target || files.length === 0) {
			return;
		}
		e.preventDefault();
		this.#field.onproblem(undefined);
		for (const queued of this.#hold(files, target.attached + this.pasting, e.currentTarget.selectionStart)) {
			await this.#attachOne(target, queued);
		}
	}

	/** The files the task, holding count attachments, can still take, each image's placeholder inserted from offset at on. */
	#hold(files: File[], count: number, at: number): { file: File; slot: string }[] {
		const out: { file: File; slot: string }[] = [];
		for (const file of files) {
			const refused = uploadProblem(file, count + out.length);
			if (refused !== '') {
				this.#field.onproblem(refused);
				continue;
			}
			const slot = file.type.startsWith('image/') ? pendingImage(file.name, this.#next++) : '';
			if (slot !== '') {
				const before = this.#field.text();
				const text = insertImage(before, at, slot);
				this.#field.settext(text);
				at += text.length - before.length;
			}
			out.push({ file, slot });
		}
		this.pasting += out.length;
		return out;
	}

	async #attachOne(to: PasteTarget, { file, slot }: { file: File; slot: string }) {
		let sent = false;
		let ref = '';
		try {
			const receipt = await to.api.upload(file);
			sent = true;
			const [stored] = await to.api.attach(to.task, [receipt.id]);
			if (stored && slot !== '') {
				ref = attachmentImage(stored.fileName, stored.id);
			}
		} catch (err) {
			this.#field.onproblem(`Could not attach ${file.name}: ${failure(err)}`);
		} finally {
			this.pasting--;
			if (slot !== '') {
				this.#field.settext(settleImage(this.#field.text(), slot, ref));
			}
			// A failed answer may follow a committed attach: read the attachments again all the same.
			if (sent) {
				to.onattached?.();
			}
		}
	}
}
