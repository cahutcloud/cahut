// The account: who is signed in, their name and handle, their e-mail
// address and notices, the language of the console, a new password, the
// other account that the console holds or adds, signing out, and deleting
// the account.
import { LogOut } from "lucide-preact";
import type { ComponentChildren } from "preact";
import { useEffect, useRef, useState } from "preact/hooks";
import { explain } from "../api";
import type { AccountDeletion, EmailChange, LeavingRoom } from "../api.gen";
import { ConfirmButton, Failure, PageHead } from "../components";
import { useConsole } from "../context";
import { lang, langs, locale, plural, setLang, words } from "../i18n";
import { useLoad } from "../load";
import { Link } from "../router";

const minPassword = 15;

const t = words({
	en: {
		differ: "The two new passwords differ.",
		account: "Account",
		at: (host: string) => `, at ${host}.`,
		language: "Language",
		languageHelp: "The console speaks this language in this browser. What the server writes, such as its messages, stays in English.",
		changePassword: "Change your password",
		personPassword:
			"This is your password in this Cahut. Your account as an administrator of the server, if you have one, keeps its own.",
		current: "Current password",
		newPassword: "New password",
		atLeast: (n: number) => `At least ${n} characters. Your other sessions end.`,
		again: "The same new password again",
		changed: "Password changed. Your other sessions have ended.",
		change: "Change the password",
		signOut: "Sign out",
		signOutTitle: "Sign out",
		sessionEnds: (when: string) => `Your session in this browser lasts until ${when} at the latest. Sign out to end it now.`,
		linkWent: (email: string) => `A link went to ${email}. Your address changes once you use it.`,
		removed: "Your address is removed.",
		email: "E-mail",
		goTo: (email: string) => (
			<>
				Links and notices go to <span class="c-mono">{email}</span>.
			</>
		),
		noEmail: "Your account has no e-mail address: links come from an administrator, and no notice reaches you.",
		waits: (email: string, until: string) => (
			<>
				<span class="c-mono">{email}</span> waits for you to use the link sent to it, until {until}.
			</>
		),
		newAddress: "New address",
		address: "Address",
		addressHelp: "A link goes to it: your address changes once you use it, within 24 hours.",
		send: "Send the link",
		remove: "Remove your address",
		off: "Notices are off, but for those about your account and your Knocks.",
		on: "Notices are on.",
		notices: "Tell me by e-mail when I join a Room, or when the access of a Window that I set ends",
		profile: "Profile",
		name: "Name",
		nameHelp: "As the people of this Cahut see it. Your personal Room takes it too, unless you gave it another title.",
		saveName: "Save the name",
		nameSaved: "Name saved.",
		handle: "Handle",
		handleHelp: (host: string, handle: string) => (
			<>
				You sign in with it. It names your personal Room too, at <span class="c-mono">{`${host}/${handle}/`}</span>.
			</>
		),
		handleWarning: (host: string, old: string, next: string) => (
			<>
				Your personal Room and its Windows move to <span class="c-mono">{`${host}/${next}/`}</span>. The links to them under{" "}
				<span class="c-mono">{`${host}/${old}/`}</span> stop working, for you and for everyone you gave them to, and{" "}
				<span class="c-mono">{old}</span> becomes free for another person or Room.
			</>
		),
		handleWarningIndividual: (host: string, old: string, next: string) => (
			<>
				Your Rooms and their Windows move: <span class="c-mono">{`${host}/${old}/`}</span> to{" "}
				<span class="c-mono">{`${host}/${next}/`}</span>, and <span class="c-mono">{`${host}/${old}-…/`}</span> to{" "}
				<span class="c-mono">{`${host}/${next}-…/`}</span>. The links to them under the old addresses stop working, for you and for
				everyone you gave them to, and <span class="c-mono">{old}</span> becomes free for another person.
			</>
		),
		changeHandle: "Change the handle",
		handleQuestion: "The old links stop working.",
		changeIt: "Change it",
		handleChanged: (handle: string) => `Your handle is now ${handle}: sign in with it from now on.`,
		deleteTitle: "Delete your account",
		deleteIntro:
			"Your account, your sessions, your tokens and the AIs you connected go for good, and your handle becomes free. This cannot be undone.",
		deleteOpen: "Delete my account…",
		goes: "What goes",
		goesTeam: "Your personal Room and the team Rooms where you are the only member, with their Windows, files and data.",
		goesRooms: "Your Rooms, with their Windows, files and data.",
		held: (windows: number, files: number) => `${plural(windows, "Window", "Windows")}, ${plural(files, "file", "files")}`,
		personalRoom: "Personal Room",
		teamRoom: "Team Room",
		room: "Room",
		drafts: "Windows you keep for yourself, in other Rooms",
		stays: "What stays",
		staysRooms: (n: number): string =>
			(n === 1 ? "A team Room that has another owner stays, without you." : "Team Rooms that have another owner stay, without you.") +
			" The files you sent there stay too, without your name.",
		staysPublished: (n: number) =>
			`What you published in other Rooms stays, without an author: ${plural(n, "Window", "Windows")}.`,
		lastAdmin: (link: boolean) => (
			<>
				You are the last administrator of this Cahut. Make another person an administrator first.
				{link && (
					<>
						{" "}
						Do it in{" "}
						<Link class="c-link" href="/people">
							People
						</Link>
						.
					</>
				)}
			</>
		),
		sharedRooms: (n: number): string =>
			n === 1
				? "You are the only owner of a team Room that has other members. Give it another owner, or delete it, first."
				: "You are the only owner of team Rooms that have other members. Give each another owner, or delete it, first.",
		otherMembers: (n: number) => plural(n, "other member", "other members"),
		typeHandle: (handle: string) => (
			<>
				Type <span class="c-mono">{handle}</span> to confirm
			</>
		),
		deleteForGood: "Delete my account for good",
		cancel: "Cancel",
		close: "Close",
	},
	fr: {
		differ: "Les deux nouveaux mots de passe diffèrent.",
		account: "Compte",
		at: (host) => `, sur ${host}.`,
		language: "Langue",
		languageHelp:
			"La console parle cette langue dans ce navigateur. Ce qu'écrit le serveur, comme ses messages d'erreur, reste en anglais.",
		changePassword: "Changer de mot de passe",
		personPassword:
			"C'est votre mot de passe dans cette Cahut. Votre compte d'administrateur du serveur, si vous en avez un, garde le sien.",
		current: "Mot de passe actuel",
		newPassword: "Nouveau mot de passe",
		atLeast: (n) => `Au moins ${n} caractères. Vos autres sessions prennent fin.`,
		again: "Le même nouveau mot de passe, une seconde fois",
		changed: "Mot de passe changé. Vos autres sessions ont pris fin.",
		change: "Changer le mot de passe",
		signOut: "Se déconnecter",
		signOutTitle: "Déconnexion",
		sessionEnds: (when) => `Votre session dans ce navigateur dure jusqu'au ${when} au plus tard. Déconnectez-vous pour la terminer maintenant.`,
		linkWent: (email) => `Un lien est parti à ${email}. Votre adresse change dès que vous l'utilisez.`,
		removed: "Votre adresse est retirée.",
		email: "E-mail",
		goTo: (email) => (
			<>
				Les liens et les notifications vont à <span class="c-mono">{email}</span>.
			</>
		),
		noEmail:
			"Votre compte n'a pas d'adresse e-mail : les liens viennent d'un administrateur, et aucune notification ne vous parvient.",
		waits: (email, until) => (
			<>
				<span class="c-mono">{email}</span> attend que vous utilisiez le lien qui lui a été envoyé, jusqu'au {until}.
			</>
		),
		newAddress: "Nouvelle adresse",
		address: "Adresse",
		addressHelp: "Un lien y part : votre adresse change dès que vous l'utilisez, dans les 24 heures.",
		send: "Envoyer le lien",
		remove: "Retirer votre adresse",
		off: "Les notifications sont désactivées, sauf celles sur votre compte et vos Knocks.",
		on: "Les notifications sont activées.",
		notices: "Me prévenir par e-mail quand je rejoins une Room, ou quand prend fin l'accès que j'ai donné à une Window",
		profile: "Profil",
		name: "Nom",
		nameHelp: "Tel que le voient les personnes de cette Cahut. Votre Room personnelle le prend aussi, sauf si vous lui avez donné un autre titre.",
		saveName: "Enregistrer le nom",
		nameSaved: "Nom enregistré.",
		handle: "Identifiant",
		handleHelp: (host, handle) => (
			<>
				Vous vous connectez avec lui. Il nomme aussi votre Room personnelle, à <span class="c-mono">{`${host}/${handle}/`}</span>.
			</>
		),
		handleWarning: (host, old, next) => (
			<>
				Votre Room personnelle et ses Windows passent à <span class="c-mono">{`${host}/${next}/`}</span>. Les liens vers elles sous{" "}
				<span class="c-mono">{`${host}/${old}/`}</span> ne marcheront plus, pour vous comme pour toutes les personnes à qui vous les avez
				donnés, et <span class="c-mono">{old}</span> devient libre pour une autre personne ou une Room.
			</>
		),
		handleWarningIndividual: (host, old, next) => (
			<>
				Vos Rooms et leurs Windows changent d'adresse : <span class="c-mono">{`${host}/${old}/`}</span> devient{" "}
				<span class="c-mono">{`${host}/${next}/`}</span>, et <span class="c-mono">{`${host}/${old}-…/`}</span> devient{" "}
				<span class="c-mono">{`${host}/${next}-…/`}</span>. Les liens vers elles sous les anciennes adresses ne marcheront plus, pour
				vous comme pour toutes les personnes à qui vous les avez donnés, et <span class="c-mono">{old}</span> devient libre pour une autre
				personne.
			</>
		),
		changeHandle: "Changer d'identifiant",
		handleQuestion: "Les anciens liens ne marcheront plus.",
		changeIt: "Changer",
		handleChanged: (handle) => `Votre identifiant est désormais ${handle} : connectez-vous avec lui à partir de maintenant.`,
		deleteTitle: "Supprimer votre compte",
		deleteIntro:
			"Votre compte, vos sessions, vos jetons et les IA que vous avez connectées sont supprimés définitivement, et votre identifiant redevient libre. Cela ne s'annule pas.",
		deleteOpen: "Supprimer mon compte…",
		goes: "Ce qui part",
		goesTeam:
			"Votre Room personnelle et les Rooms d'équipe dont vous êtes l'unique membre, avec leurs Windows, leurs fichiers et leurs données.",
		goesRooms: "Vos Rooms, avec leurs Windows, leurs fichiers et leurs données.",
		held: (windows, files) => `${plural(windows, "Window", "Windows")}, ${plural(files, "fichier", "fichiers")}`,
		personalRoom: "Room personnelle",
		teamRoom: "Room d'équipe",
		room: "Room",
		drafts: "Windows que vous gardez pour vous, dans d'autres Rooms",
		stays: "Ce qui reste",
		staysRooms: (n) =>
			(n === 1
				? "Une Room d'équipe qui a une autre personne propriétaire reste, sans vous."
				: "Les Rooms d'équipe qui ont une autre personne propriétaire restent, sans vous.") +
			" Les fichiers que vous y avez envoyés restent aussi, sans votre nom.",
		staysPublished: (n) =>
			`Ce que vous avez publié dans d'autres Rooms reste, sans auteur : ${plural(n, "Window", "Windows")}.`,
		lastAdmin: (link) => (
			<>
				Vous êtes le dernier administrateur de cette Cahut. Faites d'abord d'une autre personne un administrateur.
				{link && (
					<>
						{" "}
						Faites-le dans{" "}
						<Link class="c-link" href="/people">
							Personnes
						</Link>
						.
					</>
				)}
			</>
		),
		sharedRooms: (n) =>
			n === 1
				? "Vous êtes la seule personne propriétaire d'une Room d'équipe qui a d'autres membres. Donnez-lui d'abord une autre personne propriétaire, ou supprimez-la."
				: "Vous êtes la seule personne propriétaire de Rooms d'équipe qui ont d'autres membres. Donnez d'abord à chacune une autre personne propriétaire, ou supprimez-la.",
		otherMembers: (n) => plural(n, "autre membre", "autres membres"),
		typeHandle: (handle) => (
			<>
				Tapez <span class="c-mono">{handle}</span> pour confirmer
			</>
		),
		deleteForGood: "Supprimer mon compte définitivement",
		cancel: "Annuler",
		close: "Fermer",
	},
});

export function Account({ onSignOut, onDeleted }: { onSignOut: () => void; onDeleted: () => void }) {
	const api = useConsole();
	return (
		<>
			<PageHead label={t.account} title={api.session.name}>
				<span class="c-mono">{api.session.handle}</span>
				{t.at(location.hostname)}
			</PageHead>
			<Profile />
			{api.sendsMail && <EmailSection />}
			<Language />
			<section class="section c-card panel narrow">
				<h2 class="c-h4">{t.changePassword}</h2>
				<p class="c-small c-muted">{t.personPassword}</p>
				<ChangePassword change={(input) => api.cahut("change_password", input)} />
			</section>
			<section class="section c-card panel narrow">
				<h2 class="c-h4">{t.signOutTitle}</h2>
				<p class="c-small c-muted">
					{t.sessionEnds(new Date(api.session.expiresAt).toLocaleString(locale, { dateStyle: "long", timeStyle: "short" }))}
				</p>
				<div class="actions">
					<button class="c-btn c-btn--secondary" type="button" onClick={onSignOut}>
						<LogOut class="i" size={16} aria-hidden="true" />
						{t.signOut}
					</button>
				</div>
			</section>
			<DeleteAccount onDeleted={onDeleted} />
		</>
	);
}

/** The form that changes a password, which change sends. */
export function ChangePassword({ change }: { change: (input: { password: string; new_password: string }) => Promise<unknown> }) {
	const [password, setPassword] = useState("");
	const [next, setNext] = useState("");
	const [again, setAgain] = useState("");
	const [error, setError] = useState("");
	const [done, setDone] = useState(false);
	const submit = async (e: Event) => {
		e.preventDefault();
		setError("");
		setDone(false);
		if (next !== again) {
			setError(t.differ);
			return;
		}
		try {
			const input = { password, new_password: next };
			await change(input);
			setPassword("");
			setNext("");
			setAgain("");
			setDone(true);
		} catch (err) {
			setError(explain(err));
		}
	};
	return (
		<form class="form" onSubmit={submit}>
			<label class="c-field">
				<span class="c-field__label">{t.current}</span>
				<input class="c-input" type="password" autocomplete="current-password" required value={password} onInput={(e) => setPassword(e.currentTarget.value)} />
			</label>
			<label class="c-field">
				<span class="c-field__label">{t.newPassword}</span>
				<input class="c-input" type="password" autocomplete="new-password" minLength={minPassword} required value={next} onInput={(e) => setNext(e.currentTarget.value)} />
				<span class="c-field__help">{t.atLeast(minPassword)}</span>
			</label>
			<label class="c-field">
				<span class="c-field__label">{t.again}</span>
				<input class="c-input" type="password" autocomplete="new-password" minLength={minPassword} required value={again} onInput={(e) => setAgain(e.currentTarget.value)} />
			</label>
			{error && <Failure message={error} />}
			{done && (
				<div class="c-alert c-alert--success" role="status">
					{t.changed}
				</div>
			)}
			<div>
				<button class="c-btn c-btn--primary" type="submit">
					{t.change}
				</button>
			</div>
		</form>
	);
}

/**
 * The name and the handle of the person, which they change themselves. A
 * new handle renames their personal Room: the console says first that the
 * links to its Windows stop working, and asks again on the spot.
 */
function Profile() {
	const api = useConsole();
	const { handle: current, name: currentName } = api.session;
	const host = location.host;
	const [name, setName] = useState(currentName);
	const [handle, setHandle] = useState(current);
	const [said, setSaid] = useState("");
	const [error, setError] = useState("");
	const act = async (run: () => Promise<string>) => {
		setError("");
		setSaid("");
		try {
			setSaid(await run());
		} catch (err) {
			setError(explain(err));
		}
	};
	const saveName = (e: Event) => {
		e.preventDefault();
		act(async () => {
			const u = await api.cahut("change_name", { name });
			setName(u.name);
			api.renamed(u);
			return t.nameSaved;
		});
	};
	const changeHandle = () =>
		act(async () => {
			const u = await api.cahut("change_handle", { handle });
			api.renamed(u);
			return t.handleChanged(u.handle);
		});
	const moving = handle !== "" && handle !== current;
	return (
		<section class="section c-card panel narrow">
			<h2 class="c-h4">{t.profile}</h2>
			<form class="form" onSubmit={saveName}>
				<label class="c-field">
					<span class="c-field__label">{t.name}</span>
					<input class="c-input" type="text" autocomplete="name" maxLength={200} required value={name} onInput={(e) => setName(e.currentTarget.value)} />
					<span class="c-field__help">{t.nameHelp}</span>
				</label>
				<div>
					<button class="c-btn c-btn--primary" type="submit" disabled={name.trim() === "" || name.trim() === currentName}>
						{t.saveName}
					</button>
				</div>
			</form>
			<div class="form">
				<label class="c-field">
					<span class="c-field__label">{t.handle}</span>
					<input
						class="c-input c-mono"
						type="text"
						autocomplete="username"
						autocapitalize="none"
						spellcheck={false}
						maxLength={32}
						value={handle}
						onInput={(e) => setHandle(e.currentTarget.value.trim().toLowerCase())}
					/>
					<span class="c-field__help">{t.handleHelp(host, current)}</span>
				</label>
				{moving && (
					<>
						<div class="c-alert c-alert--warning" role="status">
							<div>{(api.individual ? t.handleWarningIndividual : t.handleWarning)(host, current, handle)}</div>
						</div>
						<div>
							<ConfirmButton label={t.changeHandle} question={t.handleQuestion} confirm={t.changeIt} danger onConfirm={changeHandle} />
						</div>
					</>
				)}
			</div>
			{said && (
				<div class="c-alert c-alert--success" role="status">
					{said}
				</div>
			)}
			{error && <Failure message={error} />}
		</section>
	);
}

/** The language of the console in this browser, which a choice changes at once. */
export function Language() {
	return (
		<section class="section c-card panel narrow">
			<h2 class="c-h4">{t.language}</h2>
			<p class="c-small c-muted">{t.languageHelp}</p>
			<fieldset class="consent__group">
				<legend class="visually-hidden">{t.language}</legend>
				{langs.map((l) => (
					<label key={l.lang} class="c-check" lang={l.lang}>
						<input type="radio" name="language" checked={l.lang === lang} onChange={() => setLang(l.lang)} />
						<span>{l.name}</span>
					</label>
				))}
			</fieldset>
		</section>
	);
}

/** What the account says of its e-mail address and notices. */
interface Mailbox {
	email?: string;
	change?: EmailChange;
	noticesOff?: boolean;
}

/**
 * The e-mail address of a person, where links and notices go, in a Cahut
 * that sends e-mail: a new one takes effect once the link sent to it is
 * used. The person also turns off the notices that are neither about their
 * account nor about a Knock. See docs/adr/0031-e-mail-through-a-relay.md and
 * docs/adr/0034-e-mail-through-the-relay-of-each-cahut-only.md.
 */
function EmailSection() {
	const api = useConsole();
	const { data, reload } = useLoad(async (): Promise<Mailbox> => {
		const a = await api.cahut("get_account", {});
		return { email: a.email, change: a.email_change, noticesOff: a.notices_off };
	});
	const [email, setEmail] = useState("");
	const [said, setSaid] = useState("");
	const [error, setError] = useState("");
	if (!data) return null;
	const act = async (run: () => Promise<string>) => {
		setError("");
		setSaid("");
		try {
			setSaid(await run());
			reload();
		} catch (err) {
			setError(explain(err));
		}
	};
	const change = (e: Event) => {
		e.preventDefault();
		act(async () => {
			const input = { email };
			const r = await api.cahut("change_email", input);
			setEmail("");
			return r.waiting ? t.linkWent(r.waiting.email) : t.removed;
		});
	};
	return (
		<section class="section c-card panel narrow">
			<h2 class="c-h4">{t.email}</h2>
			<p class="c-small">{data.email ? t.goTo(data.email) : t.noEmail}</p>
			{data.change && (
				<p class="c-small c-muted">
					{t.waits(data.change.email, new Date(data.change.expires_at).toLocaleString(locale, { dateStyle: "long", timeStyle: "short" }))}
				</p>
			)}
			<form class="form" onSubmit={change}>
				<label class="c-field">
					<span class="c-field__label">{data.email ? t.newAddress : t.address}</span>
					<input class="c-input" type="email" autocomplete="email" required value={email} onInput={(e) => setEmail(e.currentTarget.value)} />
					<span class="c-field__help">{t.addressHelp}</span>
				</label>
				<div class="actions">
					<button class="c-btn c-btn--primary" type="submit">
						{t.send}
					</button>
					{data.email && (
						<button
							class="c-btn c-btn--secondary"
							type="button"
							onClick={() =>
								act(async () => {
									await api.cahut("change_email", { email: "" });
									return t.removed;
								})
							}
						>
							{t.remove}
						</button>
					)}
				</div>
			</form>
			<label class="c-check">
				<input
					type="checkbox"
					checked={!data.noticesOff}
					onChange={(e) => {
						const off = !e.currentTarget.checked;
						act(async () => {
							await api.cahut("set_mail_notices", { off });
							return off ? t.off : t.on;
						});
					}}
				/>
				{t.notices}
			</label>
			{said && (
				<div class="c-alert c-alert--success" role="status">
					{said}
				</div>
			)}
			{error && <Failure message={error} />}
		</section>
	);
}

/** The Rooms of an account deletion, one row each: the Room, and what it says of it. */
function LeavingRooms(props: {
	rooms: LeavingRoom[];
	detail: (r: LeavingRoom) => string;
	link?: boolean;
	children?: ComponentChildren;
}) {
	return (
		<ul class="leaving">
			{props.rooms.map((r) => (
				<li key={r.room} class="leaving__row">
					{props.link ? (
						<Link class="c-link" href={`/rooms/${r.room}`}>
							{r.title || r.room}
						</Link>
					) : (
						<span>{r.title || r.room}</span>
					)}
					<span class="c-muted">{props.detail(r)}</span>
				</li>
			))}
			{props.children}
		</ul>
	);
}

/**
 * Deletes the account of the person for good. It is closed at first, and
 * shown only where the Cahut lets people delete their own account. Opened, it
 * says what would go, what would stay and what stops it, from
 * check_account_deletion; the form comes only when nothing stops it, and asks
 * for the password and the handle, typed in full. The password and the handle
 * live in this component only. Opening it moves the focus to the password, or
 * to the heading when something stops it; closing it gives the focus back to
 * the button that opened it. Once the account is deleted its session is
 * gone too: the console forgets it. See
 * docs/adr/0059-people-delete-their-own-account.md.
 */
function DeleteAccount({ onDeleted }: { onDeleted: () => void }) {
	const api = useConsole();
	const check = useLoad(() => api.cahut("check_account_deletion", {}));
	// A load that fails after the section opened keeps what the person read:
	// the server checks everything again when they delete.
	const seen = useRef<AccountDeletion | undefined>(undefined);
	if (check.data) seen.current = check.data;
	const d = seen.current;
	const [open, setOpen] = useState(false);
	const [password, setPassword] = useState("");
	const [typed, setTyped] = useState("");
	const [busy, setBusy] = useState(false);
	const [error, setError] = useState("");
	const stopped = d?.last_admin === true || (d?.shared.length ?? 0) > 0;
	// Opening the section removes the button that had the focus: the focus
	// goes to the password, or to the heading when something stops the
	// deletion, and back to the button once the section closes.
	const heading = useRef<HTMLHeadingElement>(null);
	const passwordField = useRef<HTMLInputElement>(null);
	const opener = useRef<HTMLButtonElement>(null);
	const wasOpen = useRef(false);
	useEffect(() => {
		if (open) {
			wasOpen.current = true;
			(stopped ? heading.current : passwordField.current)?.focus();
		} else if (wasOpen.current) {
			wasOpen.current = false;
			opener.current?.focus();
		}
	}, [open, stopped]);
	if (!d?.allowed) return null;

	const handle = api.session.handle;
	const typedHandle = typed.trim().toLowerCase();
	const ready = password !== "" && typedHandle === handle;
	// A Room fixed in another tab counts: the section reads again as it opens.
	const show = () => {
		check.reload();
		setOpen(true);
	};
	const close = () => {
		setOpen(false);
		setPassword("");
		setTyped("");
		setError("");
	};
	const remove = async (e: Event) => {
		e.preventDefault();
		if (!ready) return;
		setBusy(true);
		setError("");
		try {
			await api.cahut("delete_account", { password, handle: typedHandle });
			onDeleted();
		} catch (err) {
			setPassword("");
			setError(explain(err));
			setBusy(false);
			passwordField.current?.focus();
			// A Room or an administrator may have changed since the page
			// loaded: what stops the deletion replaces the form.
			check.reload();
		}
	};
	const kind = (r: LeavingRoom) => (r.kind === "personal" ? t.personalRoom : api.individual ? t.room : t.teamRoom);

	return (
		<section class="section c-card panel narrow">
			<h2 class="c-h4" ref={heading} tabIndex={-1}>
				{t.deleteTitle}
			</h2>
			<p class="c-small c-muted">{t.deleteIntro}</p>
			{!open && (
				<div class="actions">
					<button class="c-btn c-btn--secondary" type="button" ref={opener} onClick={show}>
						{t.deleteOpen}
					</button>
				</div>
			)}
			{open && (
				<>
					{(d.rooms.length > 0 || d.drafts > 0) && (
						<div class="leaving__block">
							<h3 class="leaving__title">{t.goes}</h3>
							<p class="c-small c-muted">{api.individual ? t.goesRooms : t.goesTeam}</p>
							<LeavingRooms rooms={d.rooms} detail={(r) => `${kind(r)} · ${t.held(r.windows, r.files)}`}>
								{d.drafts > 0 && (
									<li class="leaving__row">
										<span>{t.drafts}</span>
										<span class="c-muted">{plural(d.drafts, "Window", "Windows")}</span>
									</li>
								)}
							</LeavingRooms>
						</div>
					)}
					{(d.left.length > 0 || d.published > 0) && (
						<div class="leaving__block">
							<h3 class="leaving__title">{t.stays}</h3>
							{d.left.length > 0 && (
								<>
									<p class="c-small c-muted">{t.staysRooms(d.left.length)}</p>
									<LeavingRooms rooms={d.left} detail={kind} />
								</>
							)}
							{d.published > 0 && <p class="c-small c-muted">{t.staysPublished(d.published)}</p>}
						</div>
					)}
					{d.last_admin && (
						<div class="c-alert c-alert--warning" role="status">
							<div>{t.lastAdmin(api.isAdmin)}</div>
						</div>
					)}
					{d.shared.length > 0 && (
						<div class="c-alert c-alert--warning" role="status">
							<div class="leaving__block">
								<p>{t.sharedRooms(d.shared.length)}</p>
								<LeavingRooms rooms={d.shared} link detail={(r) => t.otherMembers(r.members ?? 0)} />
							</div>
						</div>
					)}
					{stopped ? (
						<div class="actions">
							<button class="c-btn c-btn--ghost" type="button" onClick={close}>
								{t.close}
							</button>
						</div>
					) : (
						<form class="form" onSubmit={remove}>
							<label class="c-field">
								<span class="c-field__label">{t.current}</span>
								<input
									class="c-input"
									type="password"
									autocomplete="current-password"
									required
									ref={passwordField}
									value={password}
									onInput={(e) => setPassword(e.currentTarget.value)}
								/>
							</label>
							<label class="c-field">
								<span class="c-field__label">{t.typeHandle(handle)}</span>
								<input
									class="c-input c-mono"
									type="text"
									autocomplete="off"
									autocapitalize="none"
									spellcheck={false}
									value={typed}
									onInput={(e) => setTyped(e.currentTarget.value)}
								/>
							</label>
							{error && <Failure message={error} />}
							<div class="actions">
								<button class="c-btn c-btn--danger" type="submit" disabled={busy || !ready}>
									{t.deleteForGood}
								</button>
								<button class="c-btn c-btn--ghost" type="button" disabled={busy} onClick={close}>
									{t.cancel}
								</button>
							</div>
						</form>
					)}
				</>
			)}
		</section>
	);
}
