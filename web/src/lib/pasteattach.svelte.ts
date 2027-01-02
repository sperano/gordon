// Files pasted, picked or dropped into a task's text field (the description editor, the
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
	/** The ids of the attachments the task holds, as last read: a pasted file is counted beside them, the files being attached and those attached since (uploadProblem). */
	attached: readonly string[];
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
	/** The attachments pasted files were stored as, on #task, that its attachments did not list yet: until they are read again, a paste counts them too. */
	#stored = new Set<string>();
	#task = '';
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
		await this.add(files, target, e.currentTarget.selectionStart);
	}

	/** Attaches files picked or dropped on the field (as a paste does), one after the other, each image named at offset at of the text. */
	async add(files: File[], target: PasteTarget, at: number) {
		if (files.length === 0) {
			return;
		}
		this.#field.onproblem(undefined);
		this.seen(target);
		const count = target.attached.length + this.#stored.size + this.pasting;
		for (const queued of this.#hold(files, count, at)) {
			await this.#attachOne(target, queued);
		}
	}

	/** Forgets the stored attachments target lists now (or all of them, for another task):
	 * call it whenever target is read again, so one deleted since is no longer counted. */
	seen(target: PasteTarget | undefined) {
		if (!target) {
			return;
		}
		if (target.task !== this.#task) {
			this.#task = target.task;
			this.#stored.clear();
			return;
		}
		for (const id of target.attached) {
			this.#stored.delete(id);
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
			if (stored && to.task === this.#task) {
				this.#stored.add(stored.id);
			}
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
