// After a file of a library is replaced, the Windows that show it keep what it
// held before: a Window never changes on its own. The console asks whether to
// update them, and calls update_window for each, as an AI would. See
// docs/adr/0067-a-library-of-files-in-each-room.md.
import { Check, CircleAlert, X } from "lucide-preact";
import { useEffect, useRef, useState } from "preact/hooks";
import { ApiError, explain } from "./api";
import type { Console } from "./context";
import { nameOf } from "./drop-zone";
import { locale, plural, words } from "./i18n";
import { Link } from "./router";

const t = words({
	en: {
		question: (n: number, name: string) => `${plural(n, "Window shows", "Windows show")} the former ${name}. Update ${n === 1 ? "it" : "them"}?`,
		help: (n: number) => `${n === 1 ? "It" : "Each"} gets a new version, and its page can go back to the one before.`,
		others: (n: number, names: string) => `${names} ${n === 1 ? "is updated too, where both show" : "are updated too, where they show"}.`,
		update: "Update",
		notNow: "Not now",
		updatingAll: (done: number, n: number) => `Updating the Windows: ${done} of ${n}`,
		allUpdated: (n: number, name: string) => `${plural(n, "Window shows", "Windows show")} the new ${name}.`,
		notAll: (n: number, name: string) => `${plural(n, "Window still shows", "Windows still show")} the former ${name}.`,
		noneLeft: (name: string) => `No Window shows the former ${name} any more.`,
		fileLost: (name: string) => `${name} may have been renamed or deleted since. The Windows that show it keep it as it was.`,
		goBack: "The page of a Window can go back to its version before.",
		waiting: "Waiting",
		updating: "Updating",
		updated: "Updated",
		gone: "No longer shows this file",
		trashed: "In the trash",
		absent: "No longer at this address",
		lost: "Not updated",
		retry: "Try again",
		dismiss: "Dismiss",
	},
	fr: {
		question: (n, name) => `${plural(n, "Window montre", "Windows montrent")} l'ancien ${name}. ${n === 1 ? "La" : "Les"} mettre à jour ?`,
		help: (n) => `${n === 1 ? "Elle" : "Chacune"} aura une nouvelle version, et sa page permet de revenir à celle d'avant.`,
		others: (n, names) => `${names} ${n === 1 ? "sera aussi mis à jour, là où les deux sont montrés" : "seront aussi mis à jour, là où ils sont montrés"}.`,
		update: "Mettre à jour",
		notNow: "Pas maintenant",
		updatingAll: (done, n) => `Mise à jour des Windows : ${done} sur ${n}`,
		allUpdated: (n, name) => `${plural(n, "Window montre", "Windows montrent")} le nouveau ${name}.`,
		notAll: (n, name) => `${plural(n, "Window montre", "Windows montrent")} encore l'ancien ${name}.`,
		noneLeft: (name) => `Plus aucune Window ne montre l'ancien ${name}.`,
		fileLost: (name) => `${name} a peut-être été renommé ou supprimé depuis. Les Windows qui le montrent le gardent tel qu'il était.`,
		goBack: "La page d'une Window permet de revenir à sa version d'avant.",
		waiting: "En attente",
		updating: "Mise à jour",
		updated: "À jour",
		gone: "Ne montre plus ce fichier",
		trashed: "Dans la corbeille",
		absent: "N'est plus à cette adresse",
		lost: "Pas mise à jour",
		retry: "Réessayer",
		dismiss: "Fermer",
	},
});

/** A Window that shows what a file held before, as room/name, and what came of its update. */
interface Outdated {
	readonly name: string;
	/** absent when no Window has this name any more, and lost when nobody knows what became of the file. */
	readonly state: "asked" | "waiting" | "updating" | "updated" | "gone" | "trashed" | "absent" | "lost" | "refused";
	/** Why it was not updated, in a sentence for the person. */
	readonly error?: string;
}

/** Whether a Window is still to update: its person has not said yet, or it was refused. */
function isOpen(w: Outdated): boolean {
	return w.state === "asked" || w.state === "refused";
}

/** Whether a Window is about to be updated. */
function isPending(w: Outdated): boolean {
	return w.state === "waiting" || w.state === "updating";
}

/** A file that was replaced, as room/name, and the Windows to update. */
interface Question {
	readonly key: number;
	readonly file: string;
	/** The upload that replaced it, which finds the file again under another name. */
	readonly upload: string;
	readonly windows: Outdated[];
}

let lastKey = 0;

/**
 * The questions that the replacements in a library leave. They belong to the
 * page, as the files on their way do: a replacement may end while another
 * screen is there, and an update goes on without its own.
 */
export class Questions {
	list: Question[] = [];
	private readonly followers = new Set<(list: Question[]) => void>();
	private readonly api: Console;
	constructor(api: Console) {
		this.api = api;
	}

	follow(follower: (list: Question[]) => void): () => void {
		this.followers.add(follower);
		return () => this.followers.delete(follower);
	}

	/** Asks about the Windows that an upload left behind, in place of what an earlier one of the same file asked. */
	ask(file: string, upload: string, windows: string[] = []): void {
		const others = this.list.filter((q) => q.file !== file);
		if (windows.length === 0) this.tell(others);
		else this.tell([...others, { key: ++lastKey, file, upload, windows: windows.map((name) => ({ name, state: "asked" })) }]);
	}

	/** Follows a file that takes another name. */
	renamed(from: string, to: string): void {
		this.tell(this.list.map((q) => (q.file === from ? { ...q, file: to } : q)));
	}

	dismiss(file: string): void {
		this.tell(this.list.filter((q) => q.file !== file));
	}

	/**
	 * Updates the Windows of a question, or those that were refused: one after
	 * the other, for each one writes to the disk of the Cahut. A Window that is
	 * refused says why, and does not stop the others.
	 *
	 * A Window keeps the version before, and no other: one update places every
	 * replaced file that is asked about, whichever question is answered. A
	 * second one would push out the version that shows them all as they were.
	 */
	async update(key: number): Promise<void> {
		const wanted = (this.find(key)?.windows ?? []).filter(isOpen).map((w) => w.name);
		const about = (name: string, of: (w: Outdated) => boolean) =>
			this.list.filter((q) => q.windows.some((w) => w.name === name && of(w))).map((q) => q.key);
		for (const name of wanted) this.show(about(name, isOpen), { name, state: "waiting" });
		for (const name of wanted) {
			// Another update took it, or a new replacement asks about it again.
			if (about(name, (w) => w.state === "waiting").length === 0) continue;
			const keys = about(name, (w) => w.state === "waiting" || isOpen(w));
			this.show(keys, { name, state: "updating" });
			try {
				for (const [k, state] of await this.updateOne(name, keys)) this.show([k], { name, state });
			} catch (err) {
				this.show(keys, { name, state: "refused", error: explain(err) });
			}
		}
	}

	/**
	 * Has a Window show what the files of the questions given by key hold now,
	 * at each of their paths, in one version. Returns what it is to say of the
	 * Window in each question.
	 */
	private async updateOne(window: string, keys: number[]): Promise<Map<number, Outdated["state"]>> {
		// Asked at the last moment: it may have changed since the question.
		const w = await this.api.cahut("get_window", { window }).catch((err: unknown) => {
			if (err instanceof ApiError && err.status === 404) return undefined;
			throw err;
		});
		if (w?.trashed_at) return new Map(keys.map((key) => [key, "trashed"]));
		const states = new Map<number, Outdated["state"]>();
		const files: { path: string; from_file: string }[] = [];
		for (const key of keys) {
			const file = this.find(key)?.file;
			if (file === undefined) continue; // dismissed meanwhile
			const shows = w?.files.filter((f) => f.from_file === file) ?? [];
			const former = shows.filter((f) => f.outdated);
			if (former.length > 0) {
				files.push(...former.map(({ path }) => ({ path, from_file: file })));
				states.set(key, "updated");
				continue;
			}
			// It shows no former file of this name: is it still that of the file?
			const now = await this.locate(key);
			if (now === undefined) states.set(key, "lost");
			else if (!w) states.set(key, "absent");
			else if (now !== file) return this.updateOne(window, keys);
			else states.set(key, shows.length > 0 ? "updated" : "gone");
		}
		if (files.length > 0) await this.api.cahut("update_window", { window, files });
		return states;
	}

	/**
	 * Returns the name that the file of a question has now: someone may have
	 * renamed it since. The end of the upload that replaced it says so, when it
	 * is asked again, and names the Windows that still show the former file: one
	 * that took another name joins the question, for its person to answer.
	 * Undefined when the file was deleted, or replaced more than a day ago.
	 */
	private async locate(key: number): Promise<string | undefined> {
		const upload = this.find(key)?.upload;
		if (upload === undefined) return undefined;
		try {
			const { file, outdated = [] } = await this.api.cahut("finish_upload", { upload });
			const join = (q: Question): Question => {
				const others = outdated.filter((name) => !q.windows.some((w) => w.name === name));
				return { ...q, file, windows: [...q.windows, ...others.map((name): Outdated => ({ name, state: "asked" }))] };
			};
			this.tell(this.list.filter((q) => q.key === key || q.file !== file).map((q) => (q.key === key ? join(q) : q)));
			return file;
		} catch (err) {
			if (err instanceof ApiError && err.code === "upload_ended") return undefined;
			throw err;
		}
	}

	private find(key: number): Question | undefined {
		return this.list.find((q) => q.key === key);
	}

	/** Says what became of a Window in the questions given by key. */
	private show(keys: number[], window: Outdated): void {
		this.tell(this.list.map((q) => (keys.includes(q.key) ? { ...q, windows: q.windows.map((w) => (w.name === window.name ? window : w)) } : q)));
	}

	private tell(list: Question[]): void {
		this.list = list;
		for (const follower of this.followers) follower(list);
	}
}

/** Returns the questions of a library, as they come and go. */
export function useQuestions(questions: Questions): Question[] {
	const [, setList] = useState(questions.list);
	useEffect(() => {
		setList(questions.list);
		return questions.follow(setList);
	}, [questions]);
	return questions.list;
}

/** The names of the other files that an update of the Windows of q places too. */
function placedWith(q: Question, list: Question[]): string[] {
	const open = new Set(q.windows.filter(isOpen).map((w) => w.name));
	return list.filter((other) => other !== q && other.windows.some((w) => isOpen(w) && open.has(w.name))).map((other) => nameOf(other.file));
}

/**
 * Asks the questions of a library, or the one that only names by its key.
 * onUpdated says that Windows were updated.
 */
export function OutdatedWindows({ questions, only, onUpdated }: { questions: Questions; only?: number; onUpdated: () => void }) {
	const list = useQuestions(questions);
	return (
		<>
			{list
				.filter((q) => only === undefined || q.key === only)
				.map((q) => (
					<Ask
						key={q.key}
						question={q}
						others={placedWith(q, list)}
						onUpdate={() => questions.update(q.key).then(onUpdated)}
						onDismiss={() => questions.dismiss(q.file)}
					/>
				))}
		</>
	);
}

function Ask(props: { question: Question; others: string[]; onUpdate: () => void; onDismiss: () => void }) {
	const { question, others, onUpdate, onDismiss } = props;
	const { file, windows } = question;
	const box = useRef<HTMLDivElement>(null);
	const title = useRef<HTMLParagraphElement>(null);
	const name = nameOf(file);
	const count = (state: Outdated["state"]) => windows.filter((w) => w.state === state).length;
	const updated = count("updated");
	const refused = count("refused");
	const lost = count("lost") > 0;
	const pending = windows.filter(isPending).length;
	const busy = pending > 0;
	// Those that an update leaves, or finds, are asked about once it ended.
	const toAsk = count("asked");
	const asked = toAsk > 0 && !busy;
	const says = busy
		? t.updatingAll(windows.length - toAsk - pending, windows.length - toAsk)
		: asked
			? t.question(toAsk, name)
			: refused > 0
				? t.notAll(refused, name)
				: lost
					? t.fileLost(name)
					: updated > 0
						? t.allUpdated(updated, name)
						: t.noneLeft(name);
	const act = () => {
		// The button goes, and the answer has the focus.
		title.current?.focus();
		onUpdate();
	};
	const dismiss = () => {
		// The focus stays near: on the button that closes the panel, or on the zone.
		const panel = box.current?.closest("dialog");
		(panel?.querySelector<HTMLElement>(".dialog__head button") ?? document.querySelector<HTMLElement>(".drop-zone input"))?.focus();
		onDismiss();
	};
	return (
		<div ref={box} class={`c-alert outdated c-alert--${asked || busy ? "info" : refused > 0 || lost ? "warning" : "success"}`} role="group" aria-label={name}>
			<div class="outdated__text">
				<p ref={title} class="outdated__title" role="status" tabIndex={-1}>
					{says}
				</p>
				<ul class="outdated__windows">
					{windows.map((w) => (
						<li key={w.name}>
							{w.state === "absent" ? (
								<span class="c-mono">{w.name}</span>
							) : (
								<Link class="c-link c-mono" href={`/rooms/${w.name}`}>
									{w.name}
								</Link>
							)}
							{w.state !== "asked" && w.state !== "refused" && (
								<span class="c-muted outdated__state">
									{w.state === "updated" && <Check class="i" size={14} aria-hidden="true" />}
									{t[w.state]}
								</span>
							)}
							{w.error && (
								<span class="outdated__error">
									<CircleAlert class="i" size={14} aria-hidden="true" />
									{w.error}
								</span>
							)}
						</li>
					))}
				</ul>
				{!busy && (asked || updated > 0) && (
					<p class="c-muted">
						{asked ? t.help(toAsk) : t.goBack} {asked && others.length > 0 && t.others(others.length, new Intl.ListFormat(locale).format(others))}
					</p>
				)}
				{asked ? (
					<div class="outdated__actions">
						<button class="c-btn c-btn--primary c-btn--sm" type="button" onClick={act}>
							{t.update}
						</button>
						<button class="c-btn c-btn--ghost c-btn--sm" type="button" onClick={dismiss}>
							{t.notNow}
						</button>
					</div>
				) : (
					refused > 0 &&
					!busy && (
						<div class="outdated__actions">
							<button class="c-btn c-btn--secondary c-btn--sm" type="button" onClick={act}>
								{t.retry}
							</button>
						</div>
					)
				)}
			</div>
			{!asked && !busy && (
				<button class="c-btn c-btn--ghost c-btn--sm icon-button" type="button" aria-label={t.dismiss} title={t.dismiss} onClick={dismiss}>
					<X class="i" size={16} aria-hidden="true" />
				</button>
			)}
		</div>
	);
}
