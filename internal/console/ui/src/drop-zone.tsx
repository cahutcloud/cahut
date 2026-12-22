// Where people send files to a library: they drop them on the page, paste
// them or choose them, and they go at once. Under it, those on their way,
// those that did not go, and what to know of those that did. The Files screen
// of a Room shows it, and so does the page of an upload link, whose person
// may have no account: it knows the library by its target alone. See
// docs/adr/0067-a-library-of-files-in-each-room.md.
import { Check, CircleAlert, RotateCw, TriangleAlert, Upload, X } from "lucide-preact";
import type { ComponentChildren } from "preact";
import { useEffect, useId, useRef, useState } from "preact/hooks";
import type { Added, LibraryFile } from "./api.gen";
import { bytes } from "./components";
import { locale, plural, words } from "./i18n";
import { isEnding, isGoing, type Sending, type Target, useUploads } from "./upload";

const t = words({
	en: {
		drop: "Drop files here, paste them, or",
		choose: "choose files",
		chooseAlone: "Choose files",
		originals: "Keep the originals",
		lighter: "Photos are made smaller, and where they were taken is erased.",
		asTheyAre: "Files go as they are, with where they were taken.",
		sending: (n: number) => `Sending ${plural(n, "file", "files")}`,
		arrived: (done: number, n: number) => `${done.toLocaleString(locale)} of ${n.toLocaleString(locale)} sent`,
		more: (n: number) => `${plural(n, "more file waits", "more files wait")} for their turn.`,
		sent: (n: number) => `${plural(n, "file", "files")} sent.`,
		notSent: (n: number) => `${plural(n, "file", "files")} not sent.`,
		cancelAll: "Cancel all",
		cancel: (name: string) => `Cancel ${name}`,
		preparing: "Preparing",
		finishing: "Finishing",
		waiting: "Waiting for the connection. It goes on where it stopped.",
		cut: "The connection was lost. Your files go on once it is back.",
		inPlace: (file: string) => `In place of ${file}`,
		retry: "Try again",
		dismiss: "Dismiss",
		heic: (n: number) => `Most browsers do not show HEIC photos. ${n === 1 ? "Send it as a JPEG." : "Send them as JPEGs."}`,
		hevc: (n: number) =>
			`Many browsers do not play ${n === 1 ? "this video" : "these videos"} (HEVC). On an iPhone, choose Most Compatible in Settings, Camera, Formats.`,
		located: (n: number): string => (n === 1 ? "It may still say where it was taken." : "They may still say where they were taken."),
	},
	fr: {
		drop: "Déposez des fichiers ici, collez-les, ou",
		choose: "choisissez des fichiers",
		chooseAlone: "Choisir des fichiers",
		originals: "Garder les originaux",
		lighter: "Les photos sont allégées, et le lieu où elles ont été prises est effacé.",
		asTheyAre: "Les fichiers partent tels quels, avec le lieu où ils ont été pris.",
		sending: (n) => `Envoi de ${plural(n, "fichier", "fichiers")}`,
		arrived: (done, n) => `${done.toLocaleString(locale)} sur ${n.toLocaleString(locale)}`,
		more: (n) => `${plural(n, "autre fichier attend", "autres fichiers attendent")} leur tour.`,
		sent: (n) => `${plural(n, "fichier envoyé", "fichiers envoyés")}.`,
		notSent: (n) => `${plural(n, "fichier non envoyé", "fichiers non envoyés")}.`,
		cancelAll: "Tout annuler",
		cancel: (name) => `Annuler ${name}`,
		preparing: "Préparation",
		finishing: "Finalisation",
		waiting: "En attente de la connexion. L'envoi reprendra où il s'est arrêté.",
		cut: "La connexion est perdue. Vos fichiers repartiront dès son retour.",
		inPlace: (file) => `À la place de ${file}`,
		retry: "Réessayer",
		dismiss: "Fermer",
		heic: (n) => `La plupart des navigateurs n'affichent pas les photos HEIC. ${n === 1 ? "Envoyez-la" : "Envoyez-les"} en JPEG.`,
		hevc: (n) =>
			`Beaucoup de navigateurs ne lisent pas ${n === 1 ? "cette vidéo" : "ces vidéos"} (HEVC). Sur un iPhone, choisissez « Le plus compatible » dans Réglages, Appareil photo, Formats.`,
		located: (n) => (n === 1 ? "Ce fichier peut encore dire où il a été pris." : "Ces fichiers peuvent encore dire où ils ont été pris."),
	},
});

/**
 * What to know of a file of a library, or of n files alike: that it will not
 * show everywhere, and that it may say where it was taken. Nothing for most.
 */
export function noteOf(f: Pick<LibraryFile, "warning" | "located">, n = 1): string {
	const says = [];
	if (f.warning === "heic") says.push(t.heic(n));
	if (f.warning === "hevc") says.push(t.hevc(n));
	if (f.located) says.push(t.located(n));
	return says.join(" ");
}

/** The name of a file of a library, without its Room. */
export function nameOf(file: string): string {
	return file.slice(file.indexOf("/") + 1);
}

/** What systems leave in folders, which nobody means to send. */
const leftovers = /^(\.DS_Store|\._.*|Thumbs\.db|desktop\.ini)$/i;

/** Returns the files that a drop holds, those of its folders included: a library has no folders. */
async function filesOf(data: DataTransfer): Promise<File[]> {
	// Both are asked at once: the browser takes the drop back after the event.
	const items = Array.from(data.items)
		.filter((item) => item.kind === "file")
		.map((item) => ({ entry: item.webkitGetAsEntry(), file: item.getAsFile() }));
	const files: File[] = [];
	const visit = async (folder: FileSystemDirectoryEntry) => {
		const reader = folder.createReader();
		// It gives a hundred entries at a time, then none.
		for (;;) {
			const entries = await new Promise<FileSystemEntry[]>((resolve, reject) => reader.readEntries(resolve, reject)).catch(() => []);
			if (entries.length === 0) return;
			for (const e of entries) {
				if (e.isDirectory) await visit(e as FileSystemDirectoryEntry);
				else await new Promise<File>((resolve, reject) => (e as FileSystemFileEntry).file(resolve, reject)).then((f) => files.push(f), () => undefined);
			}
		}
	};
	for (const { entry, file } of items) {
		if (entry?.isDirectory) await visit(entry as FileSystemDirectoryEntry);
		else if (file) files.push(file);
	}
	return files;
}

/** Whether a dialog covers the page: what is dropped or pasted is not for what it covers. */
function covered(): boolean {
	return document.querySelector("dialog[open]") !== null;
}

/**
 * Gives the focus of a button that goes away to the zone, or to what stands in
 * its place, which bears data-focus too.
 */
export function focusZone(): void {
	document.querySelector<HTMLElement>("[data-focus]")?.focus();
}

/** The most files on their way that the page names, the first ones: the others wait. */
const shown = 4;

/**
 * The zone, the choice of keeping the originals, and what goes. onAdded gets
 * each file as it enters the library, and onMissed says that one may have
 * entered it unheard. target stays the same object for as long as its files
 * matter: see useUploads. closed takes the place of the zone when nothing
 * more may go; what is on its way goes on. children show what came of the
 * files, and outcome says it to screen readers, in place of how many went.
 */
export function DropZone(props: {
	target: Target;
	onAdded?: (a: Added) => void;
	onMissed?: () => void;
	closed?: ComponentChildren;
	outcome?: string;
	children?: ComponentChildren;
}) {
	const { target, onAdded, onMissed, closed, outcome, children } = props;
	const open = !closed;
	const { list, missed, add, cancel, retry } = useUploads(target);
	const [originals, setOriginals] = useState(false);
	const [over, setOver] = useState(false);

	const send = (files: File[]) => add(files.filter((f) => !leftovers.test(f.name)), originals);
	useEffect(() => {
		// The whole page takes the drop: a browser opens a file that falls beside
		// the zone in place of the page, and what was going stops.
		const drag = (e: DragEvent) => {
			if (!e.dataTransfer?.types.includes("Files")) return;
			e.preventDefault();
			if (covered() || !open) e.dataTransfer.dropEffect = "none";
			else setOver(true);
		};
		const leave = (e: DragEvent) => {
			if (!e.relatedTarget) setOver(false);
		};
		const drop = (e: DragEvent) => {
			setOver(false);
			if (!e.dataTransfer?.types.includes("Files")) return;
			e.preventDefault();
			if (!covered() && open) filesOf(e.dataTransfer).then(send);
		};
		const paste = (e: ClipboardEvent) => {
			const files = Array.from(e.clipboardData?.files ?? []);
			if (files.length === 0 || covered() || !open) return;
			// Cells of a spreadsheet come as a text and as its picture: a field
			// takes the text.
			if (e.target instanceof HTMLElement && e.target.matches("input, textarea") && e.clipboardData?.types.includes("text/plain")) return;
			e.preventDefault();
			send(files);
		};
		addEventListener("dragover", drag);
		addEventListener("dragleave", leave);
		addEventListener("drop", drop);
		document.addEventListener("paste", paste);
		return () => {
			removeEventListener("dragover", drag);
			removeEventListener("dragleave", leave);
			removeEventListener("drop", drop);
			document.removeEventListener("paste", paste);
		};
	}, [add, originals, open]);

	// The files that were there when the screen opened are in the list that it
	// loaded.
	const told = useRef(new Set(list.filter((s) => s.added).map((s) => s.key)));
	useEffect(() => {
		for (const s of list) {
			if (!s.added || told.current.has(s.key)) continue;
			told.current.add(s.key);
			onAdded?.(s.added);
		}
	}, [list]);
	const known = useRef(missed);
	useEffect(() => {
		if (missed === known.current) return;
		known.current = missed;
		onMissed?.();
	}, [missed]);

	const remove = (files: Sending[]) => {
		for (const s of files) cancel(s.key);
		focusZone();
	};
	const again = (files: Sending[]) => {
		for (const s of files) retry(s.key);
		focusZone();
	};

	return (
		<div class="drop">
			{closed || (
				<>
					<label class="drop-zone" data-over={over || undefined}>
						<Upload class="i drop-zone__icon" size={24} aria-hidden="true" />
						<span class="drop-zone__words">
							{/* Nobody drops or pastes with a finger: the button says it all. */}
							<span class="drop-zone__mouse">{t.drop} </span>
							<span class="c-btn c-btn--primary drop-zone__button">
								<span class="drop-zone__mouse">{t.choose}</span>
								<span class="drop-zone__touch">{t.chooseAlone}</span>
							</span>
						</span>
						<input
							class="visually-hidden"
							data-focus
							type="file"
							multiple
							onChange={(e) => {
								send(Array.from(e.currentTarget.files ?? []));
								e.currentTarget.value = ""; // the same file may be given twice
							}}
						/>
					</label>
					<KeepOriginals checked={originals} onChange={setOriginals} />
				</>
			)}
			{children}
			<Sendings list={list} outcome={outcome} onRemove={remove} onRetry={again} />
		</div>
	);
}

/** Whether files go as they are, and what happens to photos otherwise. */
export function KeepOriginals({ checked, onChange }: { checked: boolean; onChange: (checked: boolean) => void }) {
	const id = useId();
	return (
		<div class="originals">
			<label class="c-check">
				<input type="checkbox" checked={checked} aria-describedby={id} onChange={(e) => onChange(e.currentTarget.checked)} />
				{t.originals}
			</label>
			<span class="c-field__help" id={id}>
				{checked ? t.asTheyAre : t.lighter}
			</span>
		</div>
	);
}

/** What goes to a library, and what came of it: how many files went, unless the page has an outcome of its own. */
function Sendings(props: { list: Sending[]; outcome?: string; onRemove: (files: Sending[]) => void; onRetry: (files: Sending[]) => void }) {
	const { list, outcome, onRemove, onRetry } = props;
	const going = list.filter(isGoing);
	const done = list.filter((s) => s.state === "done");
	const failed = list.filter((s) => s.state === "failed");
	const notes = alike(done, (s) => (s.added ? noteOf(s.added) : ""));
	const sent = outcome === undefined && going.length === 0 && done.length > 0;
	const result = [sent ? t.sent(done.length) : outcome, failed.length > 0 && t.notSent(failed.length)].filter(Boolean).join(" ");
	const live = list.length - failed.length;
	const stoppable = going.filter((s) => !isEnding(s));
	// A screen reader hears that files go, that the connection breaks and how
	// it ends, and nothing of each percent.
	const said = going.length === 0 ? result : going.some((s) => s.state === "waiting") ? t.cut : `${t.sending(live)}.`;
	return (
		<>
			<p class="visually-hidden" role="status">
				{said}
			</p>
			{(going.length > 0 || sent || failed.length > 0 || notes.length > 0) && (
				<div class="sendings">
					{going.length > 0 && live > 1 && (
						<div class="sendings__all">
							<div class="sendings__head">
								<div class="sendings__said">
									<span class="sendings__title">{t.sending(live)}</span>
									<span class="c-small c-muted sendings__count">{t.arrived(done.length, live)}</span>
								</div>
								{going.length > 1 && (
									<button class="c-btn c-btn--ghost c-btn--sm" type="button" disabled={stoppable.length === 0} onClick={() => onRemove(stoppable)}>
										{t.cancelAll}
									</button>
								)}
							</div>
							<Progress label={t.sending(live)} share={shareOf([...going, ...done])} />
						</div>
					)}
					{going.length > 0 && (
						<ul class="sendings__list">
							{going.slice(0, shown).map((s) => (
								<Going key={s.key} file={s} onCancel={() => onRemove([s])} />
							))}
						</ul>
					)}
					{going.length > shown && <p class="c-small c-muted">{t.more(going.length - shown)}</p>}
					{sent && (
						<p class="setting__done">
							<Check class="i" size={16} aria-hidden="true" />
							{t.sent(done.length)}
						</p>
					)}
					{alike(failed, (s) => s.error ?? "").map(([error, files]) => (
						<Told key={error} level="danger" files={files} onDismiss={() => onRemove(files)} onRetry={files[0].again ? () => onRetry(files) : undefined}>
							{error}
						</Told>
					))}
					{notes.map(([note, files]) => (
						<Told key={note} level="warning" files={files} onDismiss={() => onRemove(files)}>
							{files[0].added && noteOf(files[0].added, files.length)}
						</Told>
					))}
				</div>
			)}
		</>
	);
}

/** Files by what there is to say of them: twenty that fail alike say it once. Those of which there is nothing to say are left out. */
function alike(files: Sending[], says: (s: Sending) => string): [string, Sending[]][] {
	const groups = new Map<string, Sending[]>();
	for (const s of files) {
		const what = says(s);
		if (what) groups.set(what, [...(groups.get(what) ?? []), s]);
	}
	return [...groups];
}

/** How much of files went, from 0 to 1. */
export function shareOf(files: Sending[]): number {
	const given = files.reduce((n, s) => n + s.given, 0);
	return given === 0 ? 0 : files.reduce((n, s) => n + (s.given * s.sent) / Math.max(s.size, 1), 0) / given;
}

/** Says how much of files went, as in "64 %". */
export function percent(share: number): string {
	// Never 100 % before its end.
	return (Math.floor(share * 100) / 100).toLocaleString(locale, { style: "percent" });
}

function Progress({ label, share }: { label: string; share: number }) {
	return (
		<div class="gauge" role="progressbar" aria-label={label} aria-valuemin={0} aria-valuemax={100} aria-valuenow={Math.floor(share * 100)}>
			<span class="gauge__fill" style={{ width: `${share * 100}%` }} />
		</div>
	);
}

/** A file on its way: how much of it went, or what it waits for, and a button that stops it. */
function Going({ file: s, onCancel }: { file: Sending; onCancel: () => void }) {
	const share = shareOf([s]);
	const ending = isEnding(s);
	return (
		<li class="sending">
			<span class="sending__name">{s.name}</span>
			<span class="c-small c-muted sending__state">
				{[bytes(s.size), s.state === "preparing" ? t.preparing : ending ? t.finishing : percent(share)].join(" · ")}
			</span>
			<button
				class="c-btn c-btn--ghost c-btn--sm icon-button sending__cancel"
				type="button"
				aria-label={t.cancel(s.name)}
				title={t.cancel(s.name)}
				disabled={ending}
				onClick={onCancel}
			>
				<X class="i" size={16} aria-hidden="true" />
			</button>
			<div class="sending__gauge">
				<Progress label={s.name} share={share} />
			</div>
			{s.replaces && <span class="c-small c-muted sending__more">{t.inPlace(nameOf(s.replaces))}</span>}
			{s.state === "waiting" && <span class="c-small sending__more">{t.waiting}</span>}
		</li>
	);
}

/** Files, and under them what there is to say of them all: why they did not go, or what to know of them. */
export function Told(props: { level: "danger" | "warning"; files: Sending[]; children: ComponentChildren; onDismiss: () => void; onRetry?: () => void }) {
	const Icon = props.level === "danger" ? CircleAlert : TriangleAlert;
	return (
		<div class={`c-alert c-alert--${props.level} told`}>
			<Icon class="i" size={18} aria-hidden="true" />
			<div class="told__text">
				{/* The names of many do not all show at once. */}
				{props.level === "danger" && props.files.length > 1 && <p>{t.notSent(props.files.length)}</p>}
				<ul class="told__files">
					{props.files.map((s) => (
						<li key={s.key}>{s.added ? nameOf(s.added.file) : s.name}</li>
					))}
				</ul>
				<p>{props.children}</p>
				{props.onRetry && (
					<div>
						<button class="c-btn c-btn--secondary c-btn--sm" type="button" onClick={props.onRetry}>
							<RotateCw class="i" size={14} aria-hidden="true" />
							{t.retry}
						</button>
					</div>
				)}
			</div>
			<button class="c-btn c-btn--ghost c-btn--sm icon-button" type="button" aria-label={t.dismiss} title={t.dismiss} onClick={props.onDismiss}>
				<X class="i" size={16} aria-hidden="true" />
			</button>
		</div>
	);
}
