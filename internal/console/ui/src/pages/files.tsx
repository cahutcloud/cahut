// The library of a Room: the files that its people send it, which their AIs
// place in Windows. They are dropped, pasted or chosen, then shown as tiles,
// the latest first; each opens a panel that shows it, renames it, replaces it
// and deletes it. See docs/adr/0067-a-library-of-files-in-each-room.md.
import { ArrowUpRight, File as FileIcon, FileText, Film, Image, Play, Search, TriangleAlert, Upload } from "lucide-preact";
import { useCallback, useEffect, useId, useMemo, useRef, useState } from "preact/hooks";
import { ApiError, explain } from "../api";
import type { Added, FilePreview, LibraryFile } from "../api.gen";
import { agoInText, bytes, Dialog, Failure, Notice, Outcome, plural, Setting } from "../components";
import { type Console, useConsole } from "../context";
import { DropZone, KeepOriginals, nameOf, noteOf, percent, shareOf } from "../drop-zone";
import { words } from "../i18n";
import { useLoad } from "../load";
import { OutdatedWindows, Questions, useQuestions } from "../outdated";
import { Pictogram } from "../pictograms";
import { Link } from "../router";
import { isGoing, type Target, useUploads } from "../upload";
import { kindOfRoom, RoomTabs } from "./rooms";

const t = words({
	en: {
		files: "Files",
		ais: "Your AIs see the names of these files, and small previews of the photos they ask for, which go to the company that runs them.",
		notInRoom: "You are not in this Room. As an administrator, you manage its people, not its files.",
		search: "Search the files by name",
		searchShort: "Search",
		show: "Show the files of a kind",
		all: "All",
		photos: "Photos",
		videos: "Videos",
		other: "Other",
		counted: (n: number, size: string) => `${plural(n, "file", "files")} · ${size}`,
		shownBy: (n: number) => plural(n, "Window", "Windows"),
		notUsed: "Not used",
		sending: (share: string) => `Sending ${share}`,
		emptyTitle: "No file in this Room yet",
		emptyText: "Send photos, videos or PDFs, and ask an AI to place them in a Window by their names.",
		nothing: "No file matches.",
		open: "Open in a new tab",
		notShown: "This browser does not show this file.",
		sent: (ago: string) => `Sent ${ago}`,
		name: "Name",
		nameHelp: "The Windows that show the file keep it.",
		rename: "Rename",
		renamed: "Renamed.",
		replace: "Replace",
		replaceHelp: "Another file takes its place, under the same name. The Windows that show this one keep it until you update them.",
		replaced: "Replaced.",
		delete: "Delete",
		deleteHelp: "The file leaves the library for good. The Windows that show it keep it.",
		deleteQuestion: (name: string, windows: number) =>
			`Delete ${name} for good?${windows === 0 ? "" : windows === 1 ? " 1 Window still shows it, and keeps it." : ` ${windows} Windows still show it, and keep it.`}`,
		windows: "Windows that show it",
		noWindow: "No Window shows it.",
	},
	fr: {
		files: "Fichiers",
		ais: "Vos IA voient les noms de ces fichiers, et de petits aperçus des photos qu'elles demandent : ces aperçus vont à l'entreprise qui fait tourner l'IA.",
		notInRoom: "Vous n'êtes pas dans cette Room. En tant qu'administrateur, vous gérez ses personnes, pas ses fichiers.",
		search: "Chercher un fichier par son nom",
		searchShort: "Chercher",
		show: "Montrer les fichiers d'une sorte",
		all: "Tous",
		photos: "Photos",
		videos: "Vidéos",
		other: "Autres",
		counted: (n, size) => `${plural(n, "fichier", "fichiers")} · ${size}`,
		shownBy: (n) => plural(n, "Window", "Windows"),
		notUsed: "Pas utilisé",
		sending: (share) => `Envoi ${share}`,
		emptyTitle: "Pas encore de fichier dans cette Room",
		emptyText: "Envoyez des photos, des vidéos ou des PDF, et demandez à une IA de les placer dans une Window par leurs noms.",
		nothing: "Aucun fichier ne correspond.",
		open: "Ouvrir dans un nouvel onglet",
		notShown: "Ce navigateur n'affiche pas ce fichier.",
		sent: (ago) => `Envoyé ${ago}`,
		name: "Nom",
		nameHelp: "Les Windows qui montrent le fichier le gardent.",
		rename: "Renommer",
		renamed: "Renommé.",
		replace: "Remplacer",
		replaceHelp: "Un autre fichier prend sa place, sous le même nom. Les Windows qui montrent celui-ci le gardent tant que vous ne les mettez pas à jour.",
		replaced: "Remplacé.",
		delete: "Supprimer",
		deleteHelp: "Le fichier quitte la bibliothèque pour de bon. Les Windows qui le montrent le gardent.",
		deleteQuestion: (name, windows) =>
			`Supprimer ${name} pour de bon ?${windows === 0 ? "" : windows === 1 ? " 1 Window le montre encore, et le garde." : ` ${windows} Windows le montrent encore, et le gardent.`}`,
		windows: "Windows qui le montrent",
		noWindow: "Aucune Window ne le montre.",
	},
});

type Kind = "photo" | "video" | "pdf" | "other";

function kindOf(type: string): Kind {
	if (type.startsWith("image/")) return "photo";
	if (type.startsWith("video/")) return "video";
	return type.startsWith("application/pdf") ? "pdf" : "other";
}

const icons: Record<Kind, typeof FileIcon> = { photo: Image, video: Film, pdf: FileText, other: FileIcon };

const filters: [Kind | "all", string][] = [
	["all", t.all],
	["photo", t.photos],
	["video", t.videos],
	["pdf", "PDF"],
	["other", t.other],
];

/** A text as a search compares it: without case nor accents. */
function plain(s: string): string {
	return s.normalize("NFD").replace(/\p{M}/gu, "").toLowerCase();
}

/** Says how long a video lasts, as in "0:42" or "1:02:03". */
function clock(seconds: number): string {
	const s = Math.round(seconds);
	const two = (n: number) => String(n).padStart(2, "0");
	return s < 3600 ? `${Math.floor(s / 60)}:${two(s % 60)}` : `${Math.floor(s / 3600)}:${two(Math.floor(s / 60) % 60)}:${two(s % 60)}`;
}

/** Tells a file from what takes its place under the same name. */
function identity(f: LibraryFile): string {
	return `${f.changed_at} ${f.file}`;
}

/** Where the files of a Room go, and what their replacements ask. */
interface Sender {
	target: Target;
	questions: Questions;
}

// The files on their way belong to their target: a screen that comes back
// finds them with it. A session has its own.
const senders = new Map<string, Sender>();

function senderTo(api: Console, room: string): Sender {
	const key = `${api.session.token} ${room}`;
	const known = senders.get(key);
	if (known) return known;
	const questions = new Questions(api);
	const target: Target = {
		start: (input) => api.cahut("start_upload", { room, ...input }),
		finish: async (input) => {
			const added = await api.cahut("finish_upload", input);
			questions.ask(added.file, input.upload, added.outdated);
			return added;
		},
		cancel: (upload) => api.cahut("cancel_upload", { upload }),
	};
	const sender = { target, questions };
	senders.set(key, sender);
	return sender;
}

type Change = (to: (files: LibraryFile[]) => LibraryFile[]) => void;

/**
 * Keeps the files of a library: undefined until they are there, null when the
 * person is not in the Room. They are read again when the page comes back to
 * the front, for AIs and other people change them too, and on reload.
 */
function useFiles(room: string): { files?: LibraryFile[] | null; error: string; change: Change; reload: () => void } {
	const api = useConsole();
	const [files, setFiles] = useState<LibraryFile[] | null>();
	const [error, setError] = useState("");
	const round = useRef(0);
	const reading = useRef(false);
	const reload = useCallback(() => {
		const mine = ++round.current;
		const end = (to: () => void) => {
			if (mine !== round.current) return;
			reading.current = false;
			to();
		};
		reading.current = true;
		api.cahut("list_files", { room, limit: 2000 }).then(
			(said) => end(() => (setFiles(said.files), setError(""))),
			(err) =>
				end(() => {
					// An administrator manages a Room that is not theirs, without
					// its files.
					if (err instanceof ApiError && err.code === "not_in_room") setFiles(null);
					else setError(explain(err));
				}),
		);
	}, []);
	useEffect(() => {
		const seen = () => document.visibilityState === "visible" && reload();
		reload();
		document.addEventListener("visibilitychange", seen);
		// What went while the connection was cut may not have been heard.
		addEventListener("online", reload);
		return () => {
			round.current++;
			document.removeEventListener("visibilitychange", seen);
			removeEventListener("online", reload);
		};
	}, []);
	const change = useCallback<Change>((to) => {
		// From the list as it is by then: a file may arrive while another
		// changes. One that is on its way may miss both.
		setFiles((list) => list && to(list));
		if (reading.current) reload();
	}, []);
	return { files, error, change, reload };
}

export function FilesPage({ room }: { room: string }) {
	const api = useConsole();
	const about = useLoad(() => api.cahut("get_room", { room }), [room, api.roomsVersion]);
	const { files, error, change, reload } = useFiles(room);
	const { target, questions } = senderTo(api, room);
	const arrive = (f: Added) => change((list) => [f, ...list.filter((other) => other.file !== f.file)]);
	if (about.error) return <Failure message={about.error} />;
	if (!about.data) return null;
	const r = about.data;
	return (
		<>
			<div class="room-head">
				<div class="room-head__text">
					<span class="c-label">{kindOfRoom(r, api.individual)}</span>
					<h1 class="c-h1">{r.title}</h1>
				</div>
			</div>
			<RoomTabs room={r} current="files" />
			{/* A list that is there stays when it cannot be read again. */}
			{error && !files && <Failure message={error} />}
			{files === null && <Notice>{t.notInRoom}</Notice>}
			{files !== null && (
				<div class="library">
					<h2 class="visually-hidden">{t.files}</h2>
					<DropZone target={target} onAdded={arrive} onMissed={reload} />
					<OutdatedWindows questions={questions} onUpdated={reload} />
					<p class="c-small c-muted library__ais">{t.ais}</p>
					{files && <Library files={files} target={target} questions={questions} onChange={change} onReload={reload} />}
				</div>
			)}
		</>
	);
}

/** How many tiles the page draws at first, and adds as it scrolls: a library holds 2,000 files. */
const step = 200;

/** The files of a library, with what finds one, and the panel of the one that is open. */
function Library(props: { files: LibraryFile[]; target: Target; questions: Questions; onChange: Change; onReload: () => void }) {
	const { files, target, questions, onChange, onReload } = props;
	const [query, setQuery] = useState("");
	const [kind, setKind] = useState<Kind | "all">("all");
	const [open, setOpen] = useState<LibraryFile>();
	const [most, setMost] = useState(step);
	const search = useRef<HTMLInputElement>(null);
	const grid = useRef<HTMLUListElement>(null);
	const end = useRef<HTMLDivElement>(null);
	const { previews, watch } = usePreviews();

	const found = useMemo(() => {
		const wanted = plain(query).split(/\s+/).filter(Boolean);
		return files.filter((f) => {
			if (kind !== "all" && kindOf(f.type) !== kind) return false;
			const name = plain(nameOf(f.file));
			return wanted.every((word) => name.includes(word));
		});
	}, [files, query, kind]);
	useEffect(() => setMost(step), [query, kind]);
	const rest = found.length > most;
	useEffect(() => {
		if (!rest || !end.current) return;
		const observer = new IntersectionObserver(([e]) => e.isIntersecting && setMost((n) => n + step), { rootMargin: "1200px" });
		observer.observe(end.current);
		return () => observer.disconnect();
	}, [rest, most]);

	const tiles = useMemo(
		() => found.slice(0, most).map((f) => <Tile key={identity(f)} file={f} preview={previews.get(identity(f))} watch={watch} onOpen={() => setOpen(f)} />),
		[found, most, previews],
	);
	const all = kind === "all" && query.trim() === "";
	// A file that another renamed or deleted keeps its panel, as it was, until
	// its reader closes it.
	const opened = open && (files.find((f) => f.file === open.file) ?? open);
	const close = () => {
		setOpen(undefined);
		// The dialog gives the focus back to the tile that opened it, which is
		// another one after a new name, and gone after a deletion: then the
		// search has it, or the zone when that was the last file.
		requestAnimationFrame(() => {
			const tile = open && grid.current?.querySelector<HTMLElement>(`[data-file="${CSS.escape(open.file)}"]`);
			(tile || search.current || document.querySelector<HTMLElement>(".drop-zone input"))?.focus();
		});
	};
	return (
		<>
			{files.length > 0 && (
				<div class="library__find">
					<label class="c-search library__search">
						<Search class="i" size={16} aria-hidden="true" />
						<input
							ref={search}
							class="c-input"
							type="search"
							aria-label={t.search}
							placeholder={t.searchShort}
							value={query}
							onInput={(e) => setQuery(e.currentTarget.value)}
						/>
					</label>
					<div class="library__kinds" role="group" aria-label={t.show}>
						{filters.map(([k, name]) => (
							<button key={k} class="c-badge c-badge--neutral window-tag--button" type="button" aria-pressed={k === kind} onClick={() => setKind(k)}>
								{name}
							</button>
						))}
					</div>
					{/* Said to a screen reader when a search changes it, and not at
					    each file that arrives. */}
					<span class="c-small c-muted library__weight" aria-live={all ? "off" : "polite"}>
						{t.counted(
							found.length,
							bytes(found.reduce((n, f) => n + f.size, 0)),
						)}
					</span>
				</div>
			)}
			<ul ref={grid} class="files">
				{all && <OnTheirWay target={target} />}
				{tiles}
			</ul>
			{files.length === 0 && <EmptyLibrary target={target} />}
			{files.length > 0 && found.length === 0 && <p class="c-muted">{t.nothing}</p>}
			{rest && <div ref={end} />}
			{opened && (
				<FilePanel
					file={opened}
					target={target}
					questions={questions}
					onRenamed={(f) => {
						questions.renamed(opened.file, f.file);
						onChange((list) => list.map((other) => (other.file === opened.file ? f : other)));
						setOpen(f);
					}}
					onDeleted={() => {
						questions.dismiss(opened.file);
						onChange((list) => list.filter((other) => other.file !== opened.file));
						close();
					}}
					onStale={onReload}
					onClose={close}
				/>
			)}
		</>
	);
}

/** No file yet: what they are for. */
function EmptyLibrary({ target }: { target: Target }) {
	if (useUploads(target).list.some(isGoing)) return null;
	return (
		<div class="room-empty">
			<Pictogram name="room" large />
			<h3 class="c-h4">{t.emptyTitle}</h3>
			<p class="c-muted">{t.emptyText}</p>
		</div>
	);
}

/**
 * The files that go at this moment, at the place where they will be. The zone
 * says more of them, and of those that wait for their turn.
 */
function OnTheirWay({ target }: { target: Target }) {
	const { list } = useUploads(target);
	return (
		<>
			{list
				.filter((s) => (s.state === "sending" || s.state === "waiting") && !s.replaces)
				.map((s) => (
					<li key={s.key} class="file file--going" aria-hidden="true">
						<span class="file__thumb">
							<Upload size={32} />
						</span>
						<span class="file__name">{s.name}</span>
						<span class="file__use">{t.sending(percent(shareOf([s])))}</span>
					</li>
				))}
		</>
	);
}

/** Whether a file may have a picture: a photo, or a video whose first image its browser gave. */
function pictured(f: LibraryFile): boolean {
	return /^(image|video)\//.test(f.type);
}

type Watch = (tile: Element, f: LibraryFile) => () => void;

/**
 * Asks for the pictures of the tiles that come on the screen, a hundred at a
 * time: a library holds 2,000 files, and their addresses last a few hours.
 * A call that gets no answer is made again, a few times.
 */
function usePreviews(): { previews: Map<string, FilePreview>; watch: Watch } {
	const api = useConsole();
	const [previews, setPreviews] = useState(new Map<string, FilePreview>());
	const { stop, watch } = useMemo(() => {
		const files = new Map<Element, LibraryFile>();
		let wanted: LibraryFile[] = [];
		let stopped = false;
		const next = () => {
			ask(wanted.slice(0, 100));
			wanted = wanted.slice(100);
			if (wanted.length > 0) setTimeout(next);
		};
		const ask = (batch: LibraryFile[], failures = 0) => {
			if (stopped) return;
			api.cahut("preview_files", { files: batch.map((f) => f.file) }).then(
				(said) => {
					const byName = new Map(said.previews.map((p) => [p.file, p]));
					setPreviews((known) => {
						const all = new Map(known);
						for (const f of batch) {
							const p = byName.get(f.file);
							if (p) all.set(identity(f), p);
						}
						return all;
					});
				},
				(err) => {
					// Until then, or for good, the tiles keep the icon of their kind.
					const passes = !(err instanceof ApiError) || err.status >= 500 || err.status === 429;
					if (passes && failures < 5) setTimeout(() => ask(batch, failures + 1), 2000 * 2 ** failures);
				},
			);
		};
		const observer = new IntersectionObserver(
			(entries) => {
				for (const e of entries) {
					const f = files.get(e.target);
					if (!e.isIntersecting || !f) continue;
					observer.unobserve(e.target);
					// Those that come on the screen together are asked for together.
					if (wanted.push(f) === 1) setTimeout(next, 50);
				}
			},
			{ rootMargin: "400px" },
		);
		const watch: Watch = (tile, f) => {
			files.set(tile, f);
			observer.observe(tile);
			return () => {
				files.delete(tile);
				observer.unobserve(tile);
			};
		};
		const stop = () => {
			stopped = true;
			observer.disconnect();
		};
		return { stop, watch };
	}, []);
	useEffect(() => stop, []);
	return { previews, watch };
}

/** A file, as a button that opens its panel: its picture, or the icon of its kind, its name and how many Windows show it. */
function Tile({ file: f, preview, watch, onOpen }: { file: LibraryFile; preview?: FilePreview; watch: Watch; onOpen: () => void }) {
	const tile = useRef<HTMLLIElement>(null);
	// The address that showed nothing: it may be hours old, and the tile asks
	// for another one, once.
	const [lost, setLost] = useState<string>();
	useEffect(() => {
		const li = tile.current;
		if (!pictured(f) || !li) return;
		if (lost === undefined) return watch(li, f);
		// Those of a same second are the same: asked at once, it would be the
		// one that was lost.
		let leave: (() => void) | undefined;
		const timer = setTimeout(() => {
			leave = watch(li, f);
		}, 1500);
		return () => {
			clearTimeout(timer);
			leave?.();
		};
	}, [lost !== undefined]);
	const Icon = icons[kindOf(f.type)];
	// The server draws no thumbnail of an SVG, which is light by nature.
	const picture = f.type.startsWith("image/svg") ? preview?.open : preview?.thumbnail;
	const note = noteOf(f);
	const windows = f.windows?.length ?? 0;
	return (
		<li ref={tile} class="file">
			<button class="file__open" type="button" aria-haspopup="dialog" data-file={f.file} onClick={onOpen}>
				<span class="file__thumb">
					<Icon size={32} aria-hidden="true" />
					{/* Dragged, a picture would come back as a new file. */}
					{picture && picture !== lost && <img src={picture} alt="" decoding="async" draggable={false} onError={() => setLost(picture)} />}
					{f.duration !== undefined && (
						<span class="file__mark file__mark--time">
							<Play class="i" size={12} aria-hidden="true" />
							{clock(f.duration)}
						</span>
					)}
					{note && (
						<span class="file__mark file__mark--note" title={note}>
							<TriangleAlert class="i" size={14} aria-hidden="true" />
							<span class="visually-hidden">{note}</span>
						</span>
					)}
				</span>
				<span class="file__name" title={nameOf(f.file)}>
					{nameOf(f.file)}
				</span>
				<span class="file__use">{windows === 0 ? t.notUsed : t.shownBy(windows)}</span>
			</button>
		</li>
	);
}

/**
 * A file, as large as its panel, and what its Room may do with it. onStale
 * says that the list is behind the library.
 */
function FilePanel(props: {
	file: LibraryFile;
	target: Target;
	questions: Questions;
	onRenamed: (f: LibraryFile) => void;
	onDeleted: () => void;
	onStale: () => void;
	onClose: () => void;
}) {
	const api = useConsole();
	const watch = <T,>(call: Promise<T>): Promise<T> =>
		call.catch((err: unknown) => {
			if (err instanceof ApiError && (err.code === "file_not_found" || err.code === "file_changed")) props.onStale();
			throw err;
		});
	const f = props.file;
	const name = nameOf(f.file);
	const windows = f.windows ?? [];
	const note = noteOf(f);
	// Why a file was not deleted, when another took its place: said over what
	// there is to look at again, and not where the question was.
	const [changed, setChanged] = useState("");
	const head = useRef<HTMLDivElement>(null);
	useEffect(() => {
		if (changed) head.current?.scrollIntoView({ block: "center" });
	}, [changed]);
	// What a replacement asks is said there too, over the picture that came.
	// It stays when the update finds that another person renamed the file.
	const list = useQuestions(props.questions);
	const named = list.find((q) => q.file === f.file);
	const asked = useRef(named?.key);
	const asks = (list.find((q) => q.key === asked.current) ?? named)?.key;
	useEffect(() => {
		if (asks !== undefined && asks !== asked.current) head.current?.scrollIntoView({ block: "center" });
		asked.current = asks;
	}, [asks]);
	return (
		<Dialog
			title={name}
			meta={
				<span>
					{[
						f.width && f.height ? `${f.width} × ${f.height}` : "",
						f.duration === undefined ? "" : clock(f.duration),
						bytes(f.size),
						t.sent(agoInText(f.changed_at)),
					]
						.filter(Boolean)
						.join(" · ")}
				</span>
			}
			onClose={props.onClose}
		>
			{(changed || asks !== undefined) && (
				<div ref={head} class="file-says">
					{changed && <Failure message={changed} />}
					{asks !== undefined && <OutdatedWindows questions={props.questions} only={asks} onUpdated={props.onStale} />}
				</div>
			)}
			<FileView key={identity(f)} file={f} />
			{note && (
				<div class="c-alert c-alert--warning">
					<TriangleAlert class="i" size={18} aria-hidden="true" />
					<span>{note}</span>
				</div>
			)}
			<div class="settings">
				<div class="setting">
					<div class="setting__text">
						<h3 class="setting__title file-windows__title">{t.windows}</h3>
						{windows.length === 0 && <p class="c-small c-muted">{t.noWindow}</p>}
					</div>
					{windows.length > 0 && (
						<ul class="setting__more file-windows">
							{windows.map((w) => (
								<li key={w}>
									<Link class="c-link c-mono c-small" href={`/rooms/${w}`}>
										{w}
									</Link>
								</li>
							))}
						</ul>
					)}
				</div>
				<NameSetting
					name={name}
					onSave={async (to) => {
						const renamed = await watch(api.cahut("rename_file", { file: f.file, name: to }));
						setChanged("");
						props.onRenamed({ ...f, ...renamed });
						return nameOf(renamed.file);
					}}
				/>
				<ReplaceSetting file={f.file} target={props.target} onFailed={props.onStale} />
				<Setting
					title={t.delete}
					help={t.deleteHelp}
					action={t.delete}
					danger
					ask={t.deleteQuestion(name, windows.length)}
					about={identity(f)}
					onAct={async () => {
						setChanged("");
						try {
							await watch(api.cahut("delete_file", { file: f.file, changed_at: f.changed_at }));
							props.onDeleted();
						} catch (err) {
							if (!(err instanceof ApiError) || err.code !== "file_changed") throw err;
							setChanged(explain(err));
						}
						return null;
					}}
				/>
			</div>
		</Dialog>
	);
}

/** The file itself, when the browser shows it, and what opens it in its own tab: a PDF shows only there. */
function FileView({ file: f }: { file: LibraryFile }) {
	const api = useConsole();
	// Asked again for each panel: an address lasts a few hours, and the page
	// may stay open for longer.
	const { data } = useLoad(() => api.cahut("preview_files", { files: [f.file] }).catch(() => null), []);
	const [lost, setLost] = useState(false);
	const address = data?.previews[0]?.open;
	const kind = kindOf(f.type);
	const Icon = icons[kind];
	return (
		<div class="file-view">
			<div class="file-view__frame">
				{address && !lost && kind === "photo" ? (
					<img src={address} alt={nameOf(f.file)} width={f.width} height={f.height} draggable={false} onError={() => setLost(true)} />
				) : address && !lost && kind === "video" ? (
					<video src={address} controls playsInline preload="metadata" onError={() => setLost(true)} />
				) : (
					<Icon size={40} aria-hidden="true" />
				)}
			</div>
			<div class="file-view__foot">
				{address && (
					<a class="c-btn c-btn--secondary c-btn--sm" href={address} target="_blank" rel="noopener">
						<ArrowUpRight class="i" size={14} aria-hidden="true" />
						{t.open}
					</a>
				)}
				{lost && <span class="c-small c-muted">{t.notShown}</span>}
			</div>
		</div>
	);
}

/** The name of a file, which its Room changes. onSave returns the name that the file got. */
function NameSetting({ name, onSave }: { name: string; onSave: (name: string) => Promise<string> }) {
	const id = useId();
	const [to, setTo] = useState(name);
	const [busy, setBusy] = useState(false);
	const [said, setSaid] = useState("");
	const [error, setError] = useState("");
	const save = async (e: Event) => {
		e.preventDefault();
		setBusy(true);
		setError("");
		setSaid("");
		try {
			setTo(await onSave(to.trim()));
			setSaid(t.renamed);
		} catch (err) {
			setError(explain(err));
		} finally {
			setBusy(false);
		}
	};
	return (
		<form class="setting" onSubmit={save}>
			<div class="setting__text">
				<label class="setting__title" for={id}>
					{t.name}
				</label>
				<p class="c-small c-muted">{t.nameHelp}</p>
			</div>
			<div class="setting__more setting__inline">
				<input
					id={id}
					class="c-input"
					required
					autocapitalize="none"
					spellcheck={false}
					value={to}
					onInput={(e) => (setTo(e.currentTarget.value), setSaid(""))}
				/>
				<button class="c-btn c-btn--secondary" type="submit" disabled={busy || to.trim() === name}>
					{t.rename}
				</button>
			</div>
			{said && <Outcome>{said}</Outcome>}
			{error && (
				<div class="setting__more">
					<Failure message={error} />
				</div>
			)}
		</form>
	);
}

/** Sends another file in place of one. It goes on without its panel: the zone says how far it is. */
function ReplaceSetting({ file, target, onFailed }: { file: string; target: Target; onFailed: () => void }) {
	const { list, add } = useUploads(target);
	const [originals, setOriginals] = useState(false);
	const last = list.filter((s) => s.replaces === file).at(-1);
	// What an earlier panel ended is said in the zone; what it left on its way
	// is said here too.
	const [asked, setAsked] = useState(last !== undefined && isGoing(last));
	const sent = asked ? last : undefined;
	const going = sent !== undefined && isGoing(sent);
	// The file may be gone.
	const failed = sent?.state === "failed";
	useEffect(() => {
		if (failed) onFailed();
	}, [failed]);
	return (
		<div class="setting">
			<div class="setting__text">
				<span class="setting__title">{t.replace}</span>
				<p class="c-small c-muted">{t.replaceHelp}</p>
			</div>
			<div class="setting__action">
				<label class="c-btn c-btn--secondary pick" aria-disabled={going || undefined}>
					{going ? t.sending(percent(shareOf([sent]))) : t.replace}
					<input
						class="visually-hidden"
						type="file"
						disabled={going}
						onChange={(e) => {
							const [chosen] = Array.from(e.currentTarget.files ?? []);
							e.currentTarget.value = "";
							if (!chosen) return;
							setAsked(true);
							add([chosen], originals, file);
						}}
					/>
				</label>
			</div>
			<div class="setting__more">
				<KeepOriginals checked={originals} onChange={setOriginals} />
			</div>
			{sent?.state === "done" && <Outcome>{t.replaced}</Outcome>}
			{sent?.error && (
				<div class="setting__more">
					<Failure message={sent.error} />
				</div>
			)}
		</div>
	);
}
