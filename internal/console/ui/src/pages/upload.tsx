// The page of an upload link, which an AI gives to the person who talks with
// it: they send their photos from their phone, without an account, then go
// back to their conversation. The link lasts an hour, and says no more than
// describe_upload_link does. See
// docs/adr/0067-a-library-of-files-in-each-room.md.
import { Check, TriangleAlert, X } from "lucide-preact";
import type { ComponentChildren } from "preact";
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from "preact/hooks";
import { ApiError, cahut, explain } from "../api";
import type { LinkInfo } from "../api.gen";
import { bytes, Failure, Languages, LegalBeforeSignIn } from "../components";
import { DropZone, focusZone } from "../drop-zone";
import { fragment } from "../fragment";
import { locale, plural, words } from "../i18n";
import { Logo } from "../logo";
import { isGoing, type Target, useUploads } from "../upload";

type Children = ComponentChildren;

// An AI chooses its name, and people that of a Room: each stands apart in the
// sentences of Cahut, and turns none of them around. That of an AI has a weight
// of its own too, for it may hold what looks like the end of its quotation.
const t = words({
	en: {
		noLink: "This address has no link. Open the whole link that your AI gave you.",
		title: (room: string) => (
			<>
				Send files to <bdi>{room}</bdi>
			</>
		),
		ai: (name: string) => (
			<>
				“<strong><bdi>{name}</bdi></strong>”
			</>
		),
		anAI: "An AI",
		asked: (ai: Children, host: string, end: string) => (
			<>
				{ai} asked for them, at {host}. This page closes at {end}.
			</>
		),
		left: (n: number, size: string) => `This link takes ${plural(n, "more file", "more files")}, ${size} at most.`,
		keepOpen: "Keep this page open until they are all sent.",
		received: (n: number) => `${plural(n, "file", "files")} received.`,
		goBack: "Go back to your conversation and say it is done.",
		unsent: "These files had not gone when this page closed. Send them again.",
		ended: "This link has ended. Ask your AI for a new one.",
		full: "This link takes no more files. Ask your AI for a new one.",
		members: "The members of this Room and their AIs will see these files.",
		previews: (ai: Children) => <>{ai} may ask for small previews of these photos, which go to the company that runs it.</>,
		retry: "Try again",
		dismiss: "Dismiss",
	},
	fr: {
		noLink: "Cette adresse n'a pas de lien. Ouvrez en entier le lien que votre IA vous a donné.",
		title: (room) => (
			<>
				Envoyer des fichiers à <bdi>{room}</bdi>
			</>
		),
		ai: (name) => (
			<>
				« <strong><bdi>{name}</bdi></strong> »
			</>
		),
		anAI: "Une IA",
		asked: (ai, host, end) => (
			<>
				{ai} les demande, sur {host}. Cette page ferme à {end}.
			</>
		),
		left: (n, size) => `Ce lien prend encore ${plural(n, "fichier", "fichiers")}, ${size} au plus.`,
		keepOpen: "Gardez cette page ouverte jusqu'à la fin de l'envoi.",
		received: (n) => `${plural(n, "fichier reçu", "fichiers reçus")}.`,
		goBack: "Retournez à votre conversation et dites que c'est fait.",
		unsent: "Ces fichiers n'étaient pas partis quand cette page s'est fermée. Envoyez-les de nouveau.",
		ended: "Ce lien a pris fin. Demandez-en un nouveau à votre IA.",
		full: "Ce lien ne prend plus de fichiers. Demandez-en un nouveau à votre IA.",
		members: "Les membres de cette Room et leurs IA verront ces fichiers.",
		previews: (ai) => <>{ai} peut demander de petits aperçus de ces photos : ils vont à l'entreprise qui fait tourner cette IA.</>,
		retry: "Réessayer",
		dismiss: "Fermer",
	},
});

/** From how few files or bytes left the page says what the link still takes. */
const fewFiles = 20;
const fewBytes = 500e6;

/**
 * What the tab remembers. A phone closes a page that stays behind for a
 * while, and opens it again as it was: the link, which left the address, has
 * to be there, and so has what became of the files.
 */
interface Kept {
	link: string;
	/** How many files arrived. */
	received: number;
	/** The names of those that had not. */
	unsent: string[];
}

const place = "cahut.upload";

function read(): Kept {
	let kept: Kept | null = null;
	try {
		kept = JSON.parse(sessionStorage.getItem(place) ?? "null") as Kept | null;
	} catch {
		// Without storage, a page that opens again asks for its whole link.
	}
	return kept && (!fragment || kept.link === fragment) ? kept : { link: fragment, received: 0, unsent: [] };
}

function keep(kept: Kept): void {
	try {
		sessionStorage.setItem(place, JSON.stringify(kept));
	} catch {
		// As above.
	}
}

export function UploadPage() {
	const [before] = useState(read);
	useEffect(() => {
		// Another link, opened in the same tab, changes only the fragment.
		const reload = () => location.reload();
		addEventListener("hashchange", reload);
		return () => removeEventListener("hashchange", reload);
	}, []);
	return (
		<main class="auth auth--top">
			<div class="c-card auth__card auth__card--wide">
				<Logo height={32} />
				{before.link ? (
					<OpenLink before={before} />
				) : (
					<div class="c-alert c-alert--warning" role="alert">
						{t.noLink}
					</div>
				)}
			</div>
			<Languages />
			<LegalBeforeSignIn />
		</main>
	);
}

function OpenLink({ before }: { before: Kept }) {
	const { link } = before;
	const [target] = useState(
		(): Target => ({
			start: ({ name, size, originals }) => cahut("start_link_upload", { link, name, size, originals }),
			finish: (input) => cahut("finish_upload", input),
			cancel: (upload) => cahut("cancel_upload", { upload }),
		}),
	);
	const { info, ended, error, ask } = useLink(link);
	const { list } = useUploads(target);
	const busy = list.some(isGoing);
	// The files that an earlier page did not send, until each is given again: a
	// file takes out one of its name, which may come once it is prepared.
	const [unsent, setUnsent] = useState(before.unsent);
	const given = useRef(new Set<string>()).current;
	useLayoutEffect(() => {
		const still = [...unsent];
		for (const s of list) {
			const at = given.has(s.key) ? -1 : still.indexOf(s.name);
			if (at < 0) continue;
			given.add(s.key);
			still.splice(at, 1);
		}
		if (still.length < unsent.length) setUnsent(still);
	}, [list]);
	// The list forgets those that arrived once others go.
	const arrived = useRef(new Set<string>()).current;
	for (const s of list) if (s.state === "done") arrived.add(s.key);
	const received = before.received + arrived.size;
	// Those that failed too: a page that closes stops its files.
	const left = [...unsent, ...list.filter((s) => s.state !== "done").map((s) => s.name)];
	useLayoutEffect(() => keep({ link, received, unsent: left }), [received, left.join("\n")]);

	const said = useRef<HTMLDivElement>(null);
	const sent = useRef(false);
	useEffect(() => {
		if (busy) {
			sent.current = true;
		} else if (sent.current) {
			// What the link still takes, and whether its AI is still there.
			ask();
			said.current?.scrollIntoView({ block: "nearest" });
		}
	}, [busy]);

	const full = info !== undefined && !busy && (info.files_left <= 0 || info.bytes_left <= 0);
	const few = info !== undefined && !busy && !full && !ended && (info.files_left <= fewFiles || info.bytes_left < fewBytes);
	const allSent = left.length === 0;
	const outcome = !busy && received > 0 && (
		<div ref={said} class="c-alert c-alert--success">
			<Check class="i" size={18} aria-hidden="true" />
			<div>
				<strong>{t.received(received)}</strong> {allSent && t.goBack}
			</div>
		</div>
	);
	const lost = unsent.length > 0 && (
		<div class="c-alert c-alert--warning told">
			<TriangleAlert class="i" size={18} aria-hidden="true" />
			<div class="told__text">
				<ul class="told__files">
					{unsent.map((name, i) => (
						<li key={i}>{name}</li>
					))}
				</ul>
				<p>{t.unsent}</p>
			</div>
			<button
				class="c-btn c-btn--ghost c-btn--sm icon-button"
				type="button"
				aria-label={t.dismiss}
				title={t.dismiss}
				onClick={() => (setUnsent([]), focusZone())}
			>
				<X class="i" size={16} aria-hidden="true" />
			</button>
		</div>
	);
	const over = (says: string) => (
		<div class="c-alert c-alert--warning" role="alert" tabIndex={-1} data-focus>
			{says}
		</div>
	);
	if (!info) {
		return (
			<>
				{outcome}
				{lost}
				{ended && over(t.ended)}
				{error && (
					<>
						<Failure message={error} />
						<button class="c-btn c-btn--secondary" type="button" onClick={ask} data-focus>
							{t.retry}
						</button>
					</>
				)}
			</>
		);
	}
	const end = new Date(info.ends_at).toLocaleTimeString(locale, { hour: "2-digit", minute: "2-digit" });
	const ai = info.client ? t.ai(info.client) : t.anAI;
	return (
		<>
			<div class="auth__head">
				<h1 class="c-h3">{t.title(info.title)}</h1>
				<p class="c-muted">{t.asked(ai, location.hostname, end)}</p>
			</div>
			<DropZone
				target={target}
				closed={ended ? over(t.ended) : full && over(t.full)}
				outcome={received > 0 ? `${t.received(received)} ${allSent ? t.goBack : ""}` : ""}
			>
				{few && <p class="c-small">{t.left(info.files_left, bytes(info.bytes_left))}</p>}
				{busy && <p class="c-small">{t.keepOpen}</p>}
				{outcome}
				{lost}
			</DropZone>
			<p class="c-small c-muted">
				{t.members} {t.previews(ai)}
			</p>
		</>
	);
}

/** How long an upload link lasts, in milliseconds. */
const linkLasts = 3_600_000;

/**
 * Says what an upload link is for, whether it has ended, and why nothing is
 * known of it when nothing is. ask reads it again, once something may have
 * changed.
 */
function useLink(link: string): { info?: LinkInfo; ended: boolean; error: string; ask: () => void } {
	const [info, setInfo] = useState<LinkInfo>();
	const [ended, setEnded] = useState(false);
	const [error, setError] = useState("");
	// Each answer sets the timer again, that of a call that failed too.
	const [answers, setAnswers] = useState(0);
	const ask = useCallback(() => {
		cahut("describe_upload_link", { link })
			.then(
				(said) => (setInfo(said), setError("")),
				(err) => {
					const over = err instanceof ApiError && err.code === "upload_link_ended";
					if (over) setEnded(true);
					setError(over ? "" : explain(err));
				},
			)
			.finally(() => setAnswers((n) => n + 1));
	}, []);
	useEffect(ask, []);
	useEffect(() => {
		if (!info || ended) return;
		// The clock of a phone may be wrong: the Cahut alone says that the link
		// has ended. A clock that is ahead asks again, each minute, and one that
		// is late never waits for longer than a link lasts: a browser fires at
		// once a timer of more than 24 days.
		const wait = Date.parse(info.ends_at) - Date.now();
		const timer = setTimeout(ask, wait > 0 ? Math.min(wait, linkLasts) + 1000 : 60_000);
		// The timer of a page that stays behind may not run.
		const seen = () => document.visibilityState === "visible" && Date.now() > Date.parse(info.ends_at) && ask();
		document.addEventListener("visibilitychange", seen);
		return () => {
			clearTimeout(timer);
			document.removeEventListener("visibilitychange", seen);
		};
	}, [info, ended, answers]);
	return { info, ended, error, ask };
}
