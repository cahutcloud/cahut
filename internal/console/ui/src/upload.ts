// Sends files to the library of a Room, in parts, straight to the Cahut: a
// connection that breaks, or a computer that sleeps, only makes a file wait,
// then go on where the Cahut says that it stopped. See
// docs/adr/0067-a-library-of-files-in-each-room.md.
//
// The files belong to the page, and not to the screen that shows them:
// whoever opens another screen of the console meanwhile finds them again when
// they come back. Closing the page cancels them.
import { useEffect, useState } from "preact/hooks";
import { ApiError, explain, refused } from "./api";
import type { Added, FinishInput, LibraryStarted } from "./api.gen";
import { words } from "./i18n";
import { FirstLook, lighten } from "./lighten";
import { say } from "./refusals";

const t = words({
	en: { unreadable: "Your browser can no longer read this file: it was moved, changed or deleted. Choose it again." },
	fr: { unreadable: "Votre navigateur ne peut plus lire ce fichier : il a été déplacé, modifié ou supprimé. Choisissez-le de nouveau." },
});

/**
 * Where files go: the library of a Room for a person who signed in, or that
 * of an upload link. What sends to it needs nothing else of the session.
 */
export type Target = {
	/** Announces a file. replace names the file whose place it takes, if any, as room/name. */
	start(input: { name: string; size: number; originals: boolean; replace?: string }): Promise<LibraryStarted>;
	finish(input: FinishInput): Promise<Added>;
	cancel(upload: string): Promise<unknown>;
};

/** A file that goes, or went. */
export type Sending = {
	key: string;
	name: string;
	/** In bytes: that of the file, then that of what is sent, once a photo is lighter. */
	size: number;
	sent: number;
	/** The size of the file as it was given, which says what it counts for among others. */
	given: number;
	/** preparing from the moment it is given; waiting while the connection is cut. */
	state: "preparing" | "sending" | "waiting" | "done" | "failed";
	/** Why it failed, in a sentence for the person. */
	error?: string;
	/** Whether the same file may go at another try, once the library has room for one. */
	again?: boolean;
	/** The file of the library that it became. */
	added?: Added;
	/** The file whose place it takes, as room/name. */
	replaces?: string;
};

/** Whether a file is still to come: it is neither in the library nor refused. */
export function isGoing(s: Sending): boolean {
	return s.state !== "done" && s.state !== "failed";
}

/** Whether a file has all its bytes there, and enters the library: too late to cancel it. */
export function isEnding(s: Sending): boolean {
	return s.state === "sending" && s.sent >= s.size;
}

/** How many files go at once, one part of each at a time. */
const atOnce = 3;

/** The longest wait between two tries, in seconds. */
const longestWait = 30;

/** How many times in a row the Cahut may fail before a file is given up. */
const mostFailures = 8;

/**
 * How long a part may show no progress, then how long its answer may take,
 * and that of a question: past it, the connection is dead, and only another
 * one gets through.
 */
const partSilence = 30_000;
const partPatience = 60_000;
const askPatience = 10_000;

/**
 * How long the start of an upload may take, longer at each try, for a slow
 * answer would otherwise always come too late; then its end, which reads a
 * video of 500 MB whole.
 */
const startPatience = [15_000, 30_000, 60_000];
const finishPatience = [120_000];

/** How many times the Cahut may fail to take the first image of a video, before the video goes without it. */
const mostImageFailures = 3;

/** A file that the browser no longer reads: trying again would not do. */
class Unreadable extends Error {}

/** Whether what stopped a call may pass: no answer, a server that restarts, or a part to send again. */
function passes(err: unknown): boolean {
	if (err instanceof Unreadable) return false;
	if (!(err instanceof ApiError)) return true;
	if (err.status === 429) return true;
	return !err.code && (err.status >= 500 || err.status === 400 || err.status === 408 || err.status === 409);
}

/** The refusals of a file that will never go where it was to go. */
const never = ["file_empty", "file_too_large", "upload_link_ended", "upload_link_full"];

/** Whether a file will never go, whatever its person does: 413 is what a proxy says of a part that is too large for it. */
function hopeless(err: unknown): boolean {
	return err instanceof Unreadable || (err instanceof ApiError && (never.includes(err.code ?? "") || err.status === 413));
}

/** An answer that took too long. */
class Late extends Error {}

/** Waits for an answer, for so long at most, and no longer once signal says to stop. */
function within<T>(answer: Promise<T>, patience: number, signal: AbortSignal): Promise<T> {
	return new Promise((resolve, reject) => {
		const leave = () => reject(new Error("no answer"));
		const timer = setTimeout(() => reject(new Late("no answer in time")), patience);
		signal.addEventListener("abort", leave);
		answer.then(resolve, reject).finally(() => {
			clearTimeout(timer);
			signal.removeEventListener("abort", leave);
		});
	});
}

/** Waits for some seconds, or until the connection or the person comes back. */
function pause(seconds: number, signal: AbortSignal): Promise<void> {
	return new Promise((resolve) => {
		const go = () => {
			clearTimeout(timer);
			removeEventListener("online", go);
			document.removeEventListener("visibilitychange", seen);
			signal.removeEventListener("abort", go);
			resolve();
		};
		const seen = () => document.visibilityState === "visible" && go();
		const timer = setTimeout(go, seconds * 1000);
		addEventListener("online", go);
		document.addEventListener("visibilitychange", seen);
		signal.addEventListener("abort", go);
	});
}

/** The tries of a file, further and further apart until one gets through. */
class Tries {
	private waits = 0;
	private failures = 0;
	private readonly signal: AbortSignal;
	private readonly waiting: () => void;
	/** Says when a file waits, and stops with signal. */
	constructor(signal: AbortSignal, waiting: () => void) {
		this.signal = signal;
		this.waiting = waiting;
	}

	/** Something got through: the next cut starts from one second again. */
	through(): void {
		this.waits = this.failures = 0;
		holdScreen();
	}

	/** Waits after err, or throws it when another try would not do. */
	async after(err: unknown): Promise<void> {
		if (this.signal.aborted || !passes(err)) throw err;
		if (err instanceof ApiError && (err.status === 500 || err.status === 400) && ++this.failures >= mostFailures) throw err;
		this.waiting();
		await pause(Math.min(2 ** this.waits++, longestWait), this.signal);
	}

	/**
	 * Calls until an answer comes within its patience, which grows after each
	 * one that came too late, up to the last: a call that the Cahut finds wrong
	 * stays wrong. late gets an answer that comes when nobody waits for it any
	 * more.
	 */
	async insist<T>(call: () => Promise<T>, patience: number[], late?: (answer: T) => void): Promise<T> {
		for (let n = 0; ; ) {
			this.signal.throwIfAborted();
			const answer = call();
			try {
				const got = await within(answer, patience[n], this.signal);
				this.through();
				return got;
			} catch (err) {
				answer.then(late, () => undefined);
				if (err instanceof Late) n = Math.min(n + 1, patience.length - 1);
				if (err instanceof ApiError && err.status === 400) throw err;
				await this.after(err);
			}
		}
	}
}

/**
 * Asks where an upload stands, or sends it a part, and returns how many bytes
 * the Cahut holds. fetch says nothing of what it sent: a photo is one part,
 * and would stay at zero until its end.
 */
function ask(method: "GET" | "PUT", path: string, signal: AbortSignal, part?: Blob, progress?: (sent: number) => void): Promise<number> {
	return new Promise((resolve, reject) => {
		if (signal.aborted) {
			reject(new Error("canceled"));
			return;
		}
		const x = new XMLHttpRequest();
		const stop = () => x.abort();
		let timer = setTimeout(stop, part ? partSilence : askPatience);
		x.upload.onprogress = (e) => {
			clearTimeout(timer);
			timer = setTimeout(stop, e.loaded < e.total ? partSilence : partPatience);
			progress?.(e.loaded);
		};
		x.onloadend = () => {
			clearTimeout(timer);
			signal.removeEventListener("abort", stop);
			const said = x.response as { received?: number } | null;
			if (x.status === 200 && typeof said?.received === "number") resolve(said.received);
			else if (x.status === 0 || x.status === 200) reject(new Error("no answer"));
			else reject(refused(x.status, said));
		};
		signal.addEventListener("abort", stop);
		x.open(method, path);
		x.responseType = "json";
		x.send(part);
	});
}

/** The address of the parts of an upload. */
function partsOf(upload: string): string {
	return `/-/upload-part/${encodeURIComponent(upload)}`;
}

/** Whether a file is a video, of which the browser gives the first image: some systems give a file no type. */
function isVideo(file: File): boolean {
	return file.type.startsWith("video/") || /\.(mp4|m4v|mov|webm)$/i.test(file.name);
}

/** A file to send. */
interface Job {
	readonly file: File;
	readonly originals: boolean;
	readonly replace?: string;
	/** The first image of a video, which a second try of the file finds again. */
	readonly look?: FirstLook;
	readonly stop: AbortController;
	/** The secret of its upload, while it is under way. */
	upload?: string;
}

let lastKey = 0;

/** The files that go to a target. */
class Uploads {
	list: Sending[] = [];
	/** How many uploads had already ended when they were canceled: their file is in the library, and nobody heard it. */
	missed = 0;
	private readonly jobs = new Map<string, Job>();
	private readonly queue: string[] = [];
	private readonly followers = new Set<(list: Sending[]) => void>();
	private readonly target: Target;
	private running = 0;
	constructor(target: Target) {
		this.target = target;
	}

	follow(follower: (list: Sending[]) => void): () => void {
		this.followers.add(follower);
		return () => {
			this.followers.delete(follower);
			// What arrived is said once: the screen that comes back shows what is
			// on its way, and what failed.
			if (this.followers.size === 0) this.list = this.list.filter((s) => s.state !== "done");
		};
	}

	readonly add = (files: File[], originals: boolean, replace?: string): void => {
		if (files.length === 0) return;
		const added = files.map((file): Sending => {
			const key = String(++lastKey);
			this.line(key, { file, originals, replace, look: isVideo(file) ? new FirstLook(file) : undefined, stop: new AbortController() });
			return { key, name: file.name, size: file.size, sent: 0, given: file.size, state: "preparing", ...(replace && { replaces: replace }) };
		});
		// Once the files before have all arrived, these ones are counted apart.
		this.tell([...(this.list.some(isGoing) ? this.list : this.list.filter((s) => s.state === "failed")), ...added]);
		this.next();
	};

	/** Stops a file, or takes out of the list one that went or failed. */
	readonly cancel = (key: string): void => {
		const job = this.jobs.get(key);
		if (job) this.halt(key, job);
		this.jobs.delete(key);
		this.tell(this.list.filter((s) => s.key !== key));
	};

	/** Sends again, from its start, a file that failed. */
	readonly retry = (key: string): void => {
		const job = this.jobs.get(key);
		if (!job || this.list.find((s) => s.key === key)?.state !== "failed") return;
		// Another job: the one that stopped may still wait for an answer.
		this.line(key, { ...job, stop: new AbortController(), upload: undefined });
		this.show(key, { state: "preparing", name: job.file.name, size: job.file.size, sent: 0, error: undefined });
		this.next();
	};

	/** Stops the files that go, as the page closes, says so to whoever comes back to it, and returns them. */
	stop(): Sending[] {
		const going = this.list.filter(isGoing);
		for (const s of going) {
			const job = this.jobs.get(s.key);
			if (job) this.halt(s.key, job);
			this.show(s.key, { state: "failed", error: say("upload_ended", null), again: true });
		}
		return going;
	}

	/** Has a file wait for its turn. The image of a video does not: a page that nobody sees any more may load none. */
	private line(key: string, job: Job): void {
		this.jobs.set(key, job);
		this.queue.push(key);
		job.look?.line(job.stop.signal);
	}

	private halt(key: string, job: Job): void {
		const at = this.queue.indexOf(key);
		if (at >= 0) this.queue.splice(at, 1);
		job.stop.abort();
		this.drop(job);
	}

	/** Has the Cahut erase what a file sent. When it does not hear it, it does so after a day. */
	private drop(job: Job): void {
		if (job.upload) {
			this.target.cancel(job.upload).catch((err) => {
				if (!(err instanceof ApiError) || err.code !== "upload_ended") return;
				this.missed++;
				this.tell([...this.list]);
			});
		}
		job.upload = undefined;
	}

	private tell(list: Sending[]): void {
		this.list = list;
		mark(this, list.some(isGoing));
		for (const follower of this.followers) follower(list);
	}

	private show(key: string, change: Partial<Sending>): void {
		this.tell(this.list.map((s) => (s.key === key ? { ...s, ...change } : s)));
	}

	private next(): void {
		while (this.running < atOnce && this.queue.length > 0) {
			const key = this.queue.shift() as string;
			this.running++;
			this.send(key, this.jobs.get(key) as Job).finally(() => {
				this.running--;
				this.next();
			});
		}
	}

	private async send(key: string, job: Job): Promise<void> {
		const { file, originals, replace } = job;
		const { signal } = job.stop;
		const tries = new Tries(signal, () => this.show(key, { state: "waiting" }));
		try {
			const { body, name } = originals ? { body: file, name: file.name } : await lighten(file);
			if (signal.aborted) return;
			this.show(key, { name, size: body.size });
			const { upload, part_size } = await tries.insist(
				() => this.target.start({ name, size: body.size, originals, ...(replace && { replace }) }),
				startPatience,
				// Nothing will go to it: the file was canceled, or has another one.
				({ upload }) => void this.target.cancel(upload).catch(() => undefined),
			);
			job.upload = upload;
			if (signal.aborted) {
				this.drop(job);
				return;
			}
			this.show(key, { state: "sending" });
			await this.sendParts(key, body, upload, part_size, tries, signal);

			// Its own at once, unless its turn came: a file at its end does not
			// wait for the images of the others.
			const { jpeg, ...seen } = (await job.look?.take()) ?? {};
			if (jpeg) await this.sendFrame(key, upload, jpeg, tries, signal);
			if (signal.aborted) return;
			// Heard or not, an end that is asked twice gives the same file.
			const added = await tries.insist(() => this.target.finish({ upload, ...seen }), finishPatience);
			this.jobs.delete(key);
			this.show(key, { state: "done", sent: body.size, added });
		} catch (err) {
			if (signal.aborted) return;
			this.drop(job);
			this.show(key, { state: "failed", error: err instanceof Unreadable ? t.unreadable : explain(err), again: !hopeless(err) });
		}
	}

	/** Sends the first image of a video. A video without it is a video all the same. */
	private async sendFrame(key: string, upload: string, jpeg: Blob, tries: Tries, signal: AbortSignal): Promise<void> {
		try {
			for (let failures = 0; ; ) {
				try {
					await ask("PUT", `${partsOf(upload)}/thumbnail`, signal, jpeg);
					break;
				} catch (err) {
					if (err instanceof ApiError && err.status >= 500 && ++failures >= mostImageFailures) throw err;
					await tries.after(err);
				}
			}
		} catch {
			if (signal.aborted) return;
		}
		tries.through();
		this.show(key, { state: "sending" });
	}

	private async sendParts(key: string, body: Blob, upload: string, size: number, tries: Tries, signal: AbortSignal): Promise<void> {
		const path = partsOf(upload);
		let at = 0;
		let furthest = 0;
		let cut = false;
		while (at < body.size) {
			try {
				if (cut) {
					const stands = await ask("GET", path, signal);
					if (stands > at) tries.through();
					at = stands;
					cut = false;
					this.show(key, { state: "sending", sent: at });
					continue;
				}
				// A slice names a part of the file: the browser reads it from the
				// disk as it goes, and never holds a video in memory.
				const from = at;
				at = await ask("PUT", `${path}?offset=${from}`, signal, body.slice(from, from + size), (n) => {
					// Bytes that go again and again get nowhere.
					if (from + n > furthest) holdScreen();
					furthest = Math.max(furthest, from + n);
					this.show(key, { sent: Math.min(from + n, body.size) });
				});
				tries.through();
			} catch (err) {
				cut = true;
				// A file that went from the disk fails as a connection does.
				await body.slice(at, at + 1).arrayBuffer().catch(() => {
					throw new Unreadable();
				});
				await tries.after(err);
			}
		}
	}
}

/** Those that have files on their way. */
const busy = new Set<Uploads>();

/** Stops every file on its way, and returns them: the page closes, or the session of its person ends. */
export function stopUploads(): Sending[] {
	return [...busy].flatMap((u) => u.stop());
}

/** Has the browser ask before it closes a page that sends files. */
function hold(e: BeforeUnloadEvent): void {
	e.preventDefault();
}

/** How long the screen stays on when nothing goes through: a phone left alone would empty its battery. */
const screenPatience = 5 * 60_000;

/** What keeps the screen on: a phone that sleeps stops its files. A browser may have no such lock, or refuse it. */
let screenLock: Promise<WakeLockSentinel | undefined> | undefined;
let screenTimer = 0;

function releaseScreen(): void {
	clearTimeout(screenTimer);
	screenLock?.then((lock) => lock?.release());
	screenLock = undefined;
}

/**
 * Keeps the screen on for a while more: files have just begun to go,
 * something went through, or the connection or the person came back.
 */
function holdScreen(): void {
	if (busy.size === 0 || document.visibilityState !== "visible") return;
	clearTimeout(screenTimer);
	screenTimer = window.setTimeout(releaseScreen, screenPatience);
	screenLock ??= navigator.wakeLock?.request("screen").catch(() => undefined);
}

/** A browser lets go of the lock of a page that hides: it is asked again once the page is seen. */
function screenSeen(): void {
	if (document.visibilityState === "visible") holdScreen();
	else releaseScreen();
}

/** Keeps in busy who has files on their way, and watches the page for as long as one has. */
function mark(u: Uploads, going: boolean): void {
	const before = busy.size;
	if (going) busy.add(u);
	else busy.delete(u);
	if (before === 0 && busy.size > 0) {
		addEventListener("beforeunload", hold);
		addEventListener("pagehide", stopUploads);
		addEventListener("online", holdScreen);
		document.addEventListener("visibilitychange", screenSeen);
		holdScreen();
	} else if (before > 0 && busy.size === 0) {
		removeEventListener("beforeunload", hold);
		removeEventListener("pagehide", stopUploads);
		removeEventListener("online", holdScreen);
		document.removeEventListener("visibilitychange", screenSeen);
		releaseScreen();
	}
}

const all = new WeakMap<Target, Uploads>();

/**
 * Returns the files that go to a target, and what sends them. The target is
 * their only address: a screen that wants them back gives the same one, and
 * not another that does the same.
 */
export function useUploads(target: Target): {
	list: Sending[];
	/** Grows when a file may have entered the library unheard. */
	missed: number;
	/** Sends files, as they are when originals; replace names the one whose place the file takes. */
	add(files: File[], originals: boolean, replace?: string): void;
	/** Stops a file, or takes out of the list one that went or failed. */
	cancel(key: string): void;
	/** Sends again a file that failed. */
	retry(key: string): void;
} {
	let uploads = all.get(target);
	if (!uploads) {
		uploads = new Uploads(target);
		all.set(target, uploads);
	}
	const { add, cancel, retry } = uploads;
	const [, setList] = useState(uploads.list);
	useEffect(() => {
		setList(uploads.list);
		return uploads.follow(setList);
	}, [uploads]);
	return { list: uploads.list, missed: uploads.missed, add, cancel, retry };
}
