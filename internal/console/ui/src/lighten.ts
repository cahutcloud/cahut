// What the browser does to a photo or a video before it goes to a library:
// a photo of a phone becomes light enough for a page, and a HEIC photo a
// JPEG that every browser shows; a video gives its first image, which the
// server cannot read. See docs/adr/0067-a-library-of-files-in-each-room.md.

/** The long side of a photo that goes to a library, in pixels. */
const photoSide = 2560;
const photoQuality = 0.85;

/** The long side of the first image of a video, that of the thumbnails of the server. */
const frameSide = 640;
const frameQuality = 0.8;

/** How long a video may take to give its first image: some browsers never say that they cannot read one. */
const framePatience = 8000;

/** The same in a page that nobody sees: Chrome loads no video there, and the others need far less. */
const unseenPatience = 1500;

/** How long a browser may take to paint the image that it went to, then how long to leave one that does not say when it did. */
const paintPatience = 1000;
const paintPause = 250;

/** The brands of the HEIC photos, at the start of their file. */
const heicBrands = /^(heic|heix|heim|heis|hevc|hevx|hevm|hevs)$/;

/** What a file is, from its first bytes: a phone may name a HEIC photo .jpg. */
async function formatOf(file: Blob): Promise<"jpeg" | "heic" | undefined> {
	const b = new Uint8Array(await file.slice(0, 64).arrayBuffer());
	if (b[0] === 0xff && b[1] === 0xd8 && b[2] === 0xff) return "jpeg";
	const text = String.fromCharCode(...b);
	if (text.slice(4, 8) !== "ftyp") return undefined;
	// The size of the box, its name, its brand, a version, then the brands
	// that it goes by too: mif1, for one, is that of HEIC and of AVIF.
	const brands = [text.slice(8, 12)];
	for (let at = 16; at + 4 <= Math.min(b[3], b.length); at += 4) brands.push(text.slice(at, at + 4));
	return brands.some((brand) => heicBrands.test(brand)) ? "heic" : undefined;
}

/**
 * Draws an image in a JPEG, whose long side is `side` pixels at most.
 * Nothing when the browser cannot, or when what it drew does not serve.
 */
async function draw(
	image: CanvasImageSource,
	width: number,
	height: number,
	side: number,
	quality: number,
	serves: (drawn: CanvasRenderingContext2D) => boolean = () => true,
): Promise<Blob | undefined> {
	const scale = Math.min(1, side / Math.max(width, height));
	const canvas = document.createElement("canvas");
	canvas.width = Math.max(1, Math.round(width * scale));
	canvas.height = Math.max(1, Math.round(height * scale));
	try {
		const context = canvas.getContext("2d", { alpha: false });
		if (!context) return undefined;
		context.imageSmoothingQuality = "high";
		context.drawImage(image, 0, 0, canvas.width, canvas.height);
		if (!serves(context)) return undefined;
		return await new Promise((resolve) => canvas.toBlob((blob) => resolve(blob ?? undefined), "image/jpeg", quality));
	} finally {
		// Safari counts the memory of a canvas until it is collected, and
		// stops drawing once they hold too much together.
		canvas.width = canvas.height = 0;
	}
}

/** The name of a HEIC photo that became a JPEG. */
function jpegName(name: string): string {
	return /\.jpe?g$/i.test(name) ? name : `${name.replace(/\.(heic|heif|hif)$/i, "")}.jpg`;
}

async function reduce(file: File): Promise<{ body: Blob; name: string }> {
	const asIs = { body: file, name: file.name };
	try {
		const format = await formatOf(file);
		if (!format) return asIs;
		// Decoded upright, as its EXIF data says: the JPEG drawn from it has no
		// such data, and nothing turns it a second time.
		const photo = await createImageBitmap(file);
		try {
			if (format === "jpeg" && Math.max(photo.width, photo.height) <= photoSide) return asIs;
			const body = await draw(photo, photo.width, photo.height, photoSide, photoQuality);
			if (!body) return asIs;
			if (format === "heic") return { body, name: jpegName(file.name) };
			return body.size < file.size ? { body, name: file.name } : asIs;
		} finally {
			photo.close();
		}
	} catch {
		// A photo that this browser does not read, such as a HEIC one outside
		// Safari, or that it has no memory for.
		return asIs;
	}
}

/**
 * Whether an image is all black: a video that its browser had not painted, or
 * a moment of it that would say nothing of the rest.
 */
function allBlack(context: CanvasRenderingContext2D): boolean {
	const { data } = context.getImageData(0, 0, context.canvas.width, context.canvas.height);
	for (let i = 0; i < data.length; i += 4) {
		if (Math.max(data[i], data[i + 1], data[i + 2]) > 16) return false;
	}
	return true;
}

let turn: Promise<unknown> = Promise.resolve();

/**
 * Returns what to send of a file, and its name: a JPEG of more than 2,560
 * pixels made smaller, a HEIC photo made a JPEG when the browser reads it,
 * and any other file as it is, such as a PNG and its transparency, or a photo
 * that would weigh more.
 *
 * One photo at a time, whoever asks: decoded, one of 48 megapixels takes 200
 * MB, and a phone closes the page that holds too many.
 */
export function lighten(file: File): Promise<{ body: Blob; name: string }> {
	const mine = turn.then(() => reduce(file));
	turn = mine;
	return mine;
}

/**
 * Resolves once the browser paints an image of a video: Safari says that it
 * went to a moment before it has it, and draws nothing until then. Asked
 * before the video moves, or the image may come first.
 */
function painted(video: HTMLVideoElement): Promise<void> {
	return new Promise((resolve) => {
		// Firefox had no such call before 2024.
		const ask = video.requestVideoFrameCallback as HTMLVideoElement["requestVideoFrameCallback"] | undefined;
		if (ask) ask.call(video, () => resolve());
		else video.addEventListener("seeked", () => setTimeout(resolve, paintPause), { once: true });
	});
}

/** What a browser reads of a video: its first image, its size, and its duration in seconds. */
interface Frame {
	jpeg?: Blob;
	width?: number;
	height?: number;
	duration?: number;
}

/**
 * Returns the first image of a video, or what the browser can read of it:
 * nothing for a format that it does not play, and no image rather than a
 * black one.
 */
async function firstFrame(file: File): Promise<Frame> {
	const video = document.createElement("video");
	const address = URL.createObjectURL(file);
	let timer = 0;
	let leave = () => {};
	const late = new Promise<never>((_, reject) => {
		leave = () => reject(new Error("no image"));
	});
	const wait = () => {
		clearTimeout(timer);
		timer = window.setTimeout(leave, document.visibilityState === "hidden" ? unseenPatience : framePatience);
	};
	wait();
	document.addEventListener("visibilitychange", wait);
	const when = (event: string) =>
		Promise.race([
			late,
			new Promise<void>((resolve, reject) => {
				video.addEventListener(event, () => resolve(), { once: true });
				video.addEventListener("error", () => reject(new Error("not a video of this browser")), { once: true });
			}),
		]);
	const read: Frame = {};
	try {
		// Muted and inline, or an iPhone reads nothing before a touch.
		video.muted = true;
		video.playsInline = true;
		video.preload = "auto";
		const known = when("loadedmetadata");
		video.src = address;
		await known;
		if (Number.isFinite(video.duration)) read.duration = video.duration;
		if (!video.videoWidth) return read; // a sound, or a picture in a format that it does not play
		read.width = video.videoWidth;
		read.height = video.videoHeight;
		// A moment after its start: a browser may draw nothing before it was
		// asked for an image, and many videos open on black.
		const there = when("seeked");
		const paint = painted(video);
		video.currentTime = Math.min(0.5, (read.duration ?? 1) / 2);
		await there;
		await Promise.race([paint, new Promise((resolve) => setTimeout(resolve, paintPatience))]);
		read.jpeg = await draw(video, video.videoWidth, video.videoHeight, frameSide, frameQuality, (drawn) => !allBlack(drawn));
		return read;
	} catch {
		return read;
	} finally {
		clearTimeout(timer);
		document.removeEventListener("visibilitychange", wait);
		video.removeAttribute("src");
		video.load(); // lets the file go
		URL.revokeObjectURL(address);
	}
}

let looks: Promise<unknown> = Promise.resolve();

/**
 * The first image of a video, taken once. It has a line of its own, beside
 * that of the photos, and one video at a time in it.
 */
export class FirstLook {
	private readonly file: File;
	private taken?: Promise<Frame>;
	private known: Frame = {};
	constructor(file: File) {
		this.file = file;
	}

	/** Takes it when its turn comes, unless signal stopped the file by then. */
	line(signal: AbortSignal): void {
		looks = looks.then(() => (signal.aborted ? undefined : this.take()));
	}

	/** Takes it now, whatever the line, unless it is there or on its way. */
	take(): Promise<Frame> {
		this.taken ??= firstFrame(this.file).then((frame) => {
			// Another reading adds to what this one gave, and takes nothing away.
			this.known = { ...this.known, ...frame };
			// No image came of it in a page that nobody saw: another time may do.
			if (!this.known.jpeg && document.visibilityState === "hidden") this.taken = undefined;
			return this.known;
		});
		return this.taken;
	}
}
