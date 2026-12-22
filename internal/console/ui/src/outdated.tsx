// After a file of a library is replaced, the Windows that show it keep what it
// held before: a Window never changes on its own. The console asks whether to
// update them, and calls update_window for each, as an AI would. See
// docs/adr/0067-a-library-of-files-in-each-room.md.
import { Check, CircleAlert, X } from "lucide-preact";
import { useEffect, useRef, useState } from "preact/hooks";
import { explain } from "./api";
import type { Console } from "./context";
import { nameOf } from "./drop-zone";
import { plural, words } from "./i18n";
import { Link } from "./router";

const t = words({
	en: {
		question: (n: number, name: string) => `${plural(n, "Window shows", "Windows show")} the former ${name}. Update ${n === 1 ? "it" : "them"}?`,
		help: (n: number) => `${n === 1 ? "It" : "Each"} gets a new version, and its page can go back to the one before.`,
		update: "Update",
		notNow: "Not now",
		updatingAll: (done: number, n: number) => `Updating the Windows: ${done} of ${n}`,
		allUpdated: (n: number, name: string) => `${plural(n, "Window shows", "Windows show")} the new ${name}.`,
		notAll: (n: number, name: string) => `${plural(n, "Window still shows", "Windows still show")} the former ${name}.`,
		noneLeft: (name: string) => `No Window shows the former ${name} any more.`,
		goBack: "The page of a Window can go back to its version before.",
		waiting: "Waiting",
		updating: "Updating",
		updated: "Updated",
		gone: "No longer shows this file",
		trashed: "In the trash",
		retry: "Try again",
		dismiss: "Dismiss",
	},
	fr: {
		question: (n, name) => `${plural(n, "Window montre", "Windows montrent")} l'ancien ${name}. ${n === 1 ? "La" : "Les"} mettre à jour ?`,
		help: (n) => `${n === 1 ? "Elle" : "Chacune"} aura une nouvelle version, et sa page permet de revenir à celle d'avant.`,
		update: "Mettre à jour",
		notNow: "Pas maintenant",
		updatingAll: (done, n) => `Mise à jour des Windows : ${done} sur ${n}`,
		allUpdated: (n, name) => `${plural(n, "Window montre", "Windows montrent")} le nouveau ${name}.`,
		notAll: (n, name) => `${plural(n, "Window montre", "Windows montrent")} encore l'ancien ${name}.`,
		noneLeft: (name) => `Plus aucune Window ne montre l'ancien ${name}.`,
		goBack: "La page d'une Window permet de revenir à sa version d'avant.",
		waiting: "En attente",
		updating: "Mise à jour",
		updated: "À jour",
		gone: "Ne montre plus ce fichier",
		trashed: "Dans la corbeille",
		retry: "Réessayer",
		dismiss: "Fermer",
	},
});

/** A Window that shows what a file held before, as room/name, and what came of its update. */
interface Outdated {
	readonly name: string;
	readonly state: "asked" | "waiting" | "updating" | "updated" | "gone" | "trashed" | "refused";
	/** Why it was not updated, in a sentence for the person. */
	readonly error?: string;
}

/** A file that was replaced, as room/name, and the Windows to update. */
interface Question {
	readonly key: number;
	readonly file: string;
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

	/** Asks about the Windows that a replacement left behind, in place of what an earlier one of the same file asked. */
	ask(file: string, windows: string[] = []): void {
		const others = this.list.filter((q) => q.file !== file);
		if (windows.length === 0) this.tell(others);
		else this.tell([...others, { key: ++lastKey, file, windows: windows.map((name) => ({ name, state: "asked" })) }]);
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
	 */
	async update(key: number): Promise<void> {
		const find = () => this.list.find((q) => q.key === key);
		const wanted = (find()?.windows ?? []).filter((w) => w.state === "asked" || w.state === "refused").map((w) => w.name);
		for (const name of wanted) this.show(key, { name, state: "waiting" });
		for (const name of wanted) {
			const file = find()?.file;
			if (!file) return;
			this.show(key, { name, state: "updating" });
			try {
				this.show(key, { name, state: await this.updateOne(name, file) });
			} catch (err) {
				this.show(key, { name, state: "refused", error: explain(err) });
			}
		}
	}

	/** Has a Window show what a file holds now, at each of its paths, unless it no longer shows it, or is in the trash. */
	private async updateOne(window: string, file: string): Promise<Outdated["state"]> {
		// Asked at the last moment: it may have changed since the question.
		const w = await this.api.cahut("get_window", { window });
		if (w.trashed_at) return "trashed";
		const shows = w.files.filter((f) => f.from_file === file);
		const former = shows.filter((f) => f.outdated);
		if (former.length > 0) await this.api.cahut("update_window", { window, files: former.map(({ path }) => ({ path, from_file: file })) });
		return shows.length > 0 ? "updated" : "gone";
	}

	private show(key: number, window: Outdated): void {
		this.tell(this.list.map((q) => (q.key === key ? { ...q, windows: q.windows.map((w) => (w.name === window.name ? window : w)) } : q)));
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

/**
 * Asks the questions of a library, or the one of a file alone. onUpdated says
 * that Windows were updated.
 */
export function OutdatedWindows({ questions, file, onUpdated }: { questions: Questions; file?: string; onUpdated: () => void }) {
	const list = useQuestions(questions);
	return (
		<>
			{list
				.filter((q) => file === undefined || q.file === file)
				.map((q) => (
					<Ask
						key={q.key}
						question={q}
						onUpdate={() => questions.update(q.key).then(onUpdated)}
						onDismiss={() => questions.dismiss(q.file)}
					/>
				))}
		</>
	);
}

function Ask({ question: { file, windows }, onUpdate, onDismiss }: { question: Question; onUpdate: () => void; onDismiss: () => void }) {
	const box = useRef<HTMLDivElement>(null);
	const title = useRef<HTMLParagraphElement>(null);
	const name = nameOf(file);
	const count = (...states: Outdated["state"][]) => windows.filter((w) => states.includes(w.state)).length;
	const asked = count("asked") > 0;
	const updated = count("updated");
	const refused = count("refused");
	const busy = count("waiting", "updating") > 0;
	const says = asked
		? t.question(windows.length, name)
		: busy
			? t.updatingAll(windows.length - count("waiting", "updating"), windows.length)
			: refused > 0
				? t.notAll(refused, name)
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
		<div ref={box} class={`c-alert outdated c-alert--${asked || busy ? "info" : refused > 0 ? "warning" : "success"}`} role="group" aria-label={name}>
			<div class="outdated__text">
				<p ref={title} class="outdated__title" role="status" tabIndex={-1}>
					{says}
				</p>
				<ul class="outdated__windows">
					{windows.map((w) => (
						<li key={w.name}>
							<Link class="c-link c-mono" href={`/rooms/${w.name}`}>
								{w.name}
							</Link>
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
				{!busy && (asked || updated > 0) && <p class="c-muted">{asked ? t.help(windows.length) : t.goBack}</p>}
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
