// The refusals that people meet, in the words of the console. The server
// gives each a code, which never changes, and the values of its message,
// next to its message in English: the console says it in its own language.
// Every code that make console-types writes into api.gen.ts needs its
// sentence in both languages here, or the build fails. See
// docs/adr/0037-refusals-with-a-code-for-the-console.md.
import type { Refusals } from "./api.gen";
import { bytes, de, locale, plural, words } from "./i18n";

/** A sentence for each code: a string, or a function of its values. */
type Sentences = { [C in keyof Refusals]: Refusals[C] extends null ? string : (v: Refusals[C]) => string };

// The fields of the legal pages, as set_legal_links names them: terms, or
// fr.terms for its address in French. See
// docs/adr/0042-the-legal-pages-of-a-cahut.md.
const fields = words({
	en: {
		legal_notice: "Legal notice",
		terms: "Terms",
		privacy: "Privacy",
		support: "Support",
		inFrench: (field: string) => `${field}, in French`,
	},
	fr: {
		legal_notice: "Mentions légales",
		terms: "Conditions d'utilisation",
		privacy: "Confidentialité",
		support: "Assistance",
		inFrench: (field) => `${field}, en français`,
	},
});

/** The field of the form that a link of set_legal_links names, such as "Terms, in French" for fr.terms. */
function field(link: string): string {
	const french = link.startsWith("fr.");
	const page = french ? link.slice(3) : link;
	const names: Record<string, string> = { legal_notice: fields.legal_notice, terms: fields.terms, privacy: fields.privacy, support: fields.support };
	const name = names[page] ?? page;
	return french ? fields.inFrench(name) : name;
}

// What a refusal of the limits of the disk tells its reader to do: what to
// delete, for a skill or for anything else, then who gives a higher limit.
const disk = words({
	en: {
		room: (remedy: string) =>
			`delete ${remedy === "skills" ? "a skill, or files" : "files"} that no Window shows, delete Windows in the trash for good, or`,
		ask: (who: string): string =>
			who === "self"
				? "raise the limit"
				: who === "server"
					? "ask the administrators of the server for a higher limit"
					: "ask an administrator of the Cahut about a higher limit",
	},
	fr: {
		room: (remedy) =>
			`supprimez ${remedy === "skills" ? "un skill, ou des fichiers" : "des fichiers"} qu'aucune Window ne montre, supprimez définitivement des Windows de la corbeille, ou`,
		ask: (who) =>
			who === "self"
				? "relevez la limite"
				: who === "server"
					? "demandez une limite plus haute aux administrateurs du serveur"
					: "demandez une limite plus haute à un administrateur de la Cahut",
	},
});

/** What to do about a refusal of the limits of the disk. */
function makeRoom(v: { remedy: string; ask: string }): string {
	return `${disk.room(v.remedy)} ${disk.ask(v.ask)}`;
}

/** The day and the time of an instant that the server gives, as people read it. */
function when(at: string): string {
	return new Date(at).toLocaleString(locale, { dateStyle: "long", timeStyle: "short" });
}

const said = words<Sentences>({
	en: {
		account_deletion_off: "The administrators of this Cahut keep accounts: ask one of them to delete yours.",
		account_disabled: "This account is disabled: an administrator of the Cahut can enable it.",
		account_handle_mismatch: "This is not your handle.",
		account_rooms_shared: (v) =>
			v.count === 1
				? `You are the only owner of the Room ${v.rooms}, which has other members: give it another owner, or delete it, first.`
				: `You are the only owner of ${plural(v.count, "Room", "Rooms")} that have other members (${v.rooms}): give each another owner, or delete it, first.`,
		activation_link_gone: "This activation link is unknown, used or expired: ask an administrator of the Cahut for a new one.",
		cahut_disk_limit: (v) =>
			`This Cahut keeps ${bytes(v.used)}, and ${bytes(v.added)} more would take it past its limit of ${bytes(v.limit)}: ${makeRoom(v)}.`,
		cahut_disk_no_room: (v) =>
			`This Cahut has no room for ${bytes(v.added)} more, under the limit that the administrators of its server set: ${makeRoom(v)}.`,
		cahut_needs_an_admin: "The Cahut needs an administrator: make another person one first.",
		cahut_not_on_server: (v) => `This server holds no Cahut at ${v.domain}: it may have moved to another domain.`,
		cahut_suspended:
			"This Cahut is suspended by the administrators of its server. It keeps everything it holds, and opens again once they resume it: ask its administrators.",
		content_lost: "The server no longer has what this file held: replace it.",
		description_control: "The description holds a control character: write it in plain text.",
		description_too_long: (v) => `The description has ${v.length} characters: use at most ${v.limit}, a sentence or two.`,
		disk_almost_full: (v) => `The disk of the server is almost full, with ${v.free} MiB free: ask its administrator to make room.`,
		email_already_yours: (v) => `${v.email} is already your e-mail address.`,
		email_link_gone: "This link is unknown, used or expired: change your address again from your account.",
		email_taken: (v) => `${v.email} is already the e-mail address of another person of this Cahut.`,
		every_window_too_long:
			"A skill for every Window holds a SKILL.md of 16 KiB at most, since AIs receive it whole when they publish a Window: shorten it, and move the details into its files.",
		every_window_too_many: "Three skills of this Cahut are for every Window already, the most there may be: take the mark off one of them first.",
		file_changed: (v) => `The file "${v.file}" changed in the meantime: look at it again.`,
		file_empty: "This file is empty: a library takes files that hold something.",
		file_name_taken: (v) => `The name "${v.name}" is taken by another file of the Room ${v.room}: choose another.`,
		file_not_found: (v) => `There is no file "${v.file}": it may have been renamed or deleted.`,
		file_too_large: "This file is too large: a file holds 500 MB at most.",
		handle_invalid: (v) =>
			`"${v.handle}" cannot be a handle: use 2 to 32 lowercase letters, digits and hyphens, starting with a letter and ending with a letter or a digit.`,
		handle_knocks_waiting:
			"Knocks wait for you: answer them before you change your handle, since they name the addresses of your personal Room.",
		handle_reserved: (v) => `The handle "${v.handle}" is reserved: it names a page of every Cahut.`,
		handle_room_cannot_move: (v) =>
			`Your Room ${v.room} would be named ${v.name}, which another Room holds or which is too long: choose another handle.`,
		handle_taken: (v) => `The handle "${v.handle}" is taken, by a person or a Room.`,
		invitation_author_only: () =>
			"This Window opens to you alone: nobody else signs in to read it, and it has no Key. Make a share link instead, which opens once for a single reader.",
		invitation_gone:
			"This invitation does not open the Window any more: it was taken back, it expired, or the Window changed its Key or its access. Ask the person who invited you for a new one.",
		invite_address_internal: () =>
			"This Window opens to the people of the Cahut only: invite them by handle, or set its access to key first, so that each address gets a personal link.",
		invite_address_room_only: () =>
			"This Window opens to its Room only: invite its members by handle, or set its access to key first, so that each address gets a personal link.",
		invite_bad_address: (v) => `"${v.to}" is not an e-mail address: give one address alone, such as jane@example.com.`,
		invite_by_address: (v) =>
			`"${v.to}" is not an e-mail address: in this Cahut, which is individual, invite people by address, to a Window with a Key or public.`,
		invite_disabled: (v) => `${v.handle} is disabled, and cannot read the Window.`,
		invite_no_person: (v) => `No person of this Cahut has the handle "${v.to}": invite someone else by e-mail address.`,
		invite_not_in_room: (v) =>
			`${v.handle} is not in the Room ${v.room}, and this Window opens to its Room only: add them to the Room, or set its access to internal or key first.`,
		key_has_spaces: "The Key starts or ends with a space.",
		legal_link_in_french_only: (v) => `${field(v.link)}: give the address of the page for the other languages too.`,
		legal_link_invalid: (v) => `${field(v.link)}: give the address of a page, which starts with https://, or leave the field empty.`,
		library_full: "This library is full: it holds 2,000 files at most, those on their way included. Delete some before you add others.",
		listing_invalid: () =>
			"Give the address of the listing of this Cahut in the directory of Claude, which starts with https://claude.ai/directory/, or leave the field empty.",
		key_too_long: (v) => `The Key has more than ${plural(v.limit, "character", "characters")}.`,
		key_too_short: (v) => `The Key has ${plural(v.length, "character", "characters")}: give it ${v.limit} at least, or let Cahut draw one.`,
		name_empty: "Give a name.",
		name_too_long: "This name is too long.",
		no_mail: "This Cahut sends no e-mail: an administrator of the Cahut sets its relay first, on the page E-mail of the console.",
		no_mail_to_invite: "This Cahut sends no e-mail: give them the address of the Window yourself, with its Key if it has one.",
		no_password_link: "This Cahut sends no e-mail: an administrator of the Cahut can give you a new link.",
		not_in_room: (v) => `You are not in the Room ${v.room}: only its members have access to it, and the owners of a team Room can add you.`,
		password_too_long: (v) => `The password has ${plural(v.length, "character", "characters")}: use at most ${v.limit}.`,
		password_too_short: (v) => `The password has ${plural(v.length, "character", "characters")}: use at least ${v.limit}.`,
		person_disk_limit: (v) =>
			v.person === ""
				? `Your Windows and your files keep ${bytes(v.used)}, and ${bytes(v.added)} more would take them past your limit of ${bytes(v.limit)}: ${makeRoom(v)}.`
				: `The Windows and the files of ${v.person} keep ${bytes(v.used)}, and ${bytes(v.added)} more would take them past the limit of each person, ${bytes(v.limit)}: ${makeRoom(v)}.`,
		room_name_invalid: (v) =>
			`"${v.name}" cannot be the name of a Room: use 1 to 63 lowercase letters, digits and hyphens, starting and ending with a letter or a digit.`,
		room_name_reserved: (v) => `The name "${v.name}" is reserved: it names a page of every Cahut.`,
		room_name_taken: (v) => `The name "${v.name}" is taken, by a Room or a person: choose another.`,
		room_name_unavailable: (v) => `The name "${v.name}" is not available: choose another.`,
		room_name_yours: (v) => `You already have a Room "${v.name}": choose another name.`,
		report_decided: (v) => `Report ${v.report} is decided already: it no longer waits.`,
		report_note_too_long: (v) => `Keep the note to ${plural(v.limit, "character", "characters")}.`,
		room_needs_an_owner: (v) => `The Room ${v.room} needs an owner: make another person one first.`,
		room_not_found: (v) => `There is no Room "${v.room}" among yours: it may have been deleted, or you may have left it.`,
		server_account_disabled: "This account is disabled: another administrator of the server can enable it.",
		server_activation_link_gone:
			"This activation link is unknown, used or expired: ask another administrator of the server for a new one, or run cahut admin link on the server.",
		session_ended: "Your session has ended: sign in again.",
		setup_done: (v) => `The Cahut of ${v.domain} has people already: sign in at its console.`,
		setup_link_gone: "This link to the first start does not work any more: it was used, it expired, or it is for another address.",
		share_link_end_past: (v) => `This end is past: a share link ends between now and ${when(v.latest)}.`,
		share_link_ended: () => "This share link has ended already: it opens nothing more.",
		share_link_label: (v) => `Write the label on one line, in ${plural(v.limit, "character", "characters")} at most.`,
		share_link_openings: (v) => `Give a number of readers from 1 to ${v.limit}, or none for any number.`,
		share_link_public: () => "This Window is public: its permanent address opens it to anyone. Copy that link instead.",
		share_link_too_long: (v) => `A share link lasts 30 days at most: give an end before ${when(v.latest)}.`,
		skill_admins_only: "Only the administrators of this Cahut write its skills: write this one among your own.",
		skill_has_scripts: (v) =>
			`"${v.path}" is under scripts/, and a skill of a Cahut holds no scripts: some AIs would run them on the computer of each person. Leave out scripts/, and say in SKILL.md what to do instead.`,
		skill_header_invalid: () =>
			"The header of SKILL.md is not valid: it opens with a line ---, gives name and description, each on a line of its own, then closes with a line ---.",
		skill_name_differs: "The name in the header of SKILL.md is not the name of this skill: keep its name, or write a new skill under the other one.",
		skill_name_invalid:
			"This cannot be the name of a skill: use 1 to 64 lowercase letters, digits and hyphens, such as charte-acme, without a hyphen at either end or two in a row.",
		skill_name_reserved: "The name cahut is kept for the skill of the plugin for Claude: give your skill another name.",
		skill_not_found: "There is no skill of this name that you may read: it may have been deleted.",
		skill_path_conflict: (v) =>
			`"${v.path}" clashes with another file of the skill: give each file once, whatever its case, and never a file where a folder goes.`,
		skill_path_invalid: (v) =>
			`"${v.path}" cannot be the path of a file of a skill: use a relative path such as references/deck.md, with / between folders, no part that starts with a dot, and not SKILL.md.`,
		skill_scope_individual: "This Cahut is individual, and has no skills of the Cahut: write the skill among your own.",
		skill_too_large: "This skill is too large: a SKILL.md holds 64 KiB at most, each of its files 2 MiB, and a skill 100 files and 4 MiB in all.",
		skill_too_many: "There are 50 skills here already, the most there may be: delete one before you add another.",
		skill_zip_invalid: () =>
			"This is not the zip of a skill: it holds a SKILL.md at its root or in a single folder, as AI clients export them, and no link or path that leaves it.",
		tag_invalid: (v) => `"${v.tag}" cannot be a tag: use 1 to 32 letters, digits and hyphens, such as q3-review.`,
		tags_too_many: (v) => `${v.count} tags, and a Window carries ${v.limit} at most: remove some.`,
		title_empty: "The title is empty: give one.",
		title_too_long: "The title is too long: shorten it.",
		too_many_attempts_from_address: "Too many attempts from this address: wait a minute.",
		too_many_invitations: (v) =>
			`You and your AIs sent ${plural(v.sent, "invitation", "invitations")} in the last 24 hours, and ${v.limit} is the most: send the rest later.`,
		too_many_refused_sign_ins: (v) =>
			`Too many refused sign-ins for this account: try again in ${plural(v.minutes, "minute", "minutes")}.`,
		too_many_share_links: (v) =>
			`This Window has ${v.limit} share links that stand, the most: take one back before you make another.`,
		too_many_share_links_today: (v) =>
			`You and your AIs made ${plural(v.made, "share link", "share links")} in the last 24 hours, and ${v.limit} is the most: make the rest later.`,
		too_many_sign_ins_at_once: "Too many sign-ins at once: try again in a few seconds.",
		upload_ended: "This upload is over: it was canceled, it was left for too long, or the file it would replace was deleted. Send the file again.",
		upload_incomplete: () => "This file did not arrive whole: try again.",
		upload_larger_than_announced: (v) => `This file is larger than the size announced when it started, ${bytes(v.size)}: try again.`,
		upload_link_ended: "This link no longer works: ask the person or the AI that gave it to you for a new one.",
		upload_link_full: "This link takes 200 files and 2 GB in all, and this file goes beyond: ask the person or the AI that gave it to you for a new one.",
		upload_link_no_room: "There is no room left for this file where it goes. The members of its Room can make some, from the console.",
		window_name_invalid: (v) =>
			`"${v.name}" cannot be the name of a Window: use 1 to 63 lowercase letters, digits and hyphens, starting and ending with a letter or a digit.`,
		window_author_only: (v) => `Only the author of this Window, ${v.author}, can keep it for themself.`,
		window_name_taken: (v) => `The name "${v.name}" is taken in the Room ${v.room}, by a Window or one in its trash: choose another.`,
		window_without_author: () =>
			"This Window has no author since the person it was published for was deleted: it opens to its Room, its Cahut, a Key or the public.",
		window_withdrawn: (v) =>
			`The moderators of this Cahut withdrew ${v.room}/${v.window}: nothing in it changes until they reinstate it. Their reason: ${v.reason}`,
		window_withdrawn_by_host: (v) => `The administrators of the server withdrew ${v.room}/${v.window}: only they change its reason or reinstate it.`,
		withdrawal_reason_invalid: (v) =>
			`Give the reason of the withdrawal, in ${plural(v.limit, "character", "characters")} at most: the members of the Room of the Window read it.`,
		wrong_current_password: "The current password is wrong.",
		wrong_handle_or_password: "Wrong handle or password.",
	},
	fr: {
		account_deletion_off: "Les administrateurs de cette Cahut gardent les comptes : demandez à l'un d'eux de supprimer le vôtre.",
		account_disabled: "Ce compte est désactivé : un administrateur de la Cahut peut le réactiver.",
		account_handle_mismatch: "Ce n'est pas votre identifiant.",
		account_rooms_shared: (v) =>
			v.count === 1
				? `Vous êtes la seule personne propriétaire de la Room ${v.rooms}, qui a d'autres membres : donnez-lui d'abord une autre personne propriétaire, ou supprimez-la.`
				: `Vous êtes la seule personne propriétaire de ${plural(v.count, "Room", "Rooms")} qui ont d'autres membres (${v.rooms}) : donnez d'abord à chacune une autre personne propriétaire, ou supprimez-la.`,
		activation_link_gone:
			"Ce lien d'activation est inconnu, déjà utilisé ou expiré : demandez-en un nouveau à un administrateur de la Cahut.",
		cahut_disk_limit: (v) =>
			`Cette Cahut occupe ${bytes(v.used)}, et y ajouter ${bytes(v.added)} dépasserait sa limite de ${bytes(v.limit)} : ${makeRoom(v)}.`,
		cahut_disk_no_room: (v) =>
			`Cette Cahut n'a pas la place pour ${bytes(v.added)} de plus, sous la limite fixée par les administrateurs de son serveur : ${makeRoom(v)}.`,
		cahut_needs_an_admin: "La Cahut a besoin d'un administrateur : faites d'abord d'une autre personne un administrateur.",
		cahut_not_on_server: (v) => `Ce serveur ne tient aucune Cahut à ${v.domain} : elle a peut-être changé de domaine.`,
		cahut_suspended:
			"Cette Cahut est suspendue par les administrateurs de son serveur. Elle garde tout ce qu'elle contient, et rouvre dès qu'ils la réactivent : demandez à ses administrateurs.",
		content_lost: "Le serveur n'a plus le contenu de ce fichier : remplacez-le.",
		description_control: "La description contient un caractère de contrôle : écrivez-la en texte simple.",
		description_too_long: (v) => `La description fait ${v.length} caractères : ${v.limit} au plus, une phrase ou deux.`,
		disk_almost_full: (v) =>
			`Le disque du serveur est presque plein, avec ${v.free} Mio libres : demandez à son administrateur de faire de la place.`,
		email_already_yours: (v) => `${v.email} est déjà votre adresse e-mail.`,
		email_link_gone: "Ce lien est inconnu, déjà utilisé ou expiré : changez de nouveau votre adresse depuis votre compte.",
		email_taken: (v) => `${v.email} est déjà l'adresse e-mail d'une autre personne de cette Cahut.`,
		every_window_too_long:
			"Un skill pour chaque Window tient dans un SKILL.md de 16 Kio au plus, car les IA le reçoivent en entier quand elles publient une Window : raccourcissez-le, et mettez les détails dans ses fichiers.",
		every_window_too_many: "Trois skills de cette Cahut sont déjà pour chaque Window, le plus qu'il puisse y en avoir : retirez d'abord la marque de l'un d'eux.",
		file_changed: (v) => `Le fichier « ${v.file} » a changé entre-temps : regardez-le de nouveau.`,
		file_empty: "Ce fichier est vide : une bibliothèque prend des fichiers qui contiennent quelque chose.",
		file_name_taken: (v) => `Le nom « ${v.name} » est déjà pris par un autre fichier de la Room ${v.room} : choisissez-en un autre.`,
		file_not_found: (v) => `Il n'y a pas de fichier « ${v.file} » : il a peut-être été renommé ou supprimé.`,
		file_too_large: "Ce fichier est trop gros : un fichier fait 500 Mo au plus.",
		handle_invalid: (v) =>
			`« ${v.handle} » ne peut pas être un identifiant : utilisez de 2 à 32 lettres minuscules, chiffres et tirets, en commençant par une lettre et en finissant par une lettre ou un chiffre.`,
		handle_knocks_waiting:
			"Des Knocks vous attendent : répondez-y avant de changer d'identifiant, car ils nomment les adresses de votre Room personnelle.",
		handle_reserved: (v) => `L'identifiant « ${v.handle} » est réservé : il nomme une page de chaque Cahut.`,
		handle_room_cannot_move: (v) =>
			`Votre Room ${v.room} s'appellerait ${v.name}, nom qu'une autre Room porte déjà ou qui est trop long : choisissez un autre identifiant.`,
		handle_taken: (v) => `L'identifiant « ${v.handle} » est déjà pris, par une personne ou une Room.`,
		invitation_author_only: () =>
			"Cette Window ne s'ouvre qu'à vous : personne d'autre ne s'y connecte pour la lire, et elle n'a pas de Key. Faites plutôt un lien de partage, qui s'ouvre une fois pour une seule personne.",
		invitation_gone:
			"Cette invitation n'ouvre plus la Window : elle a été retirée, elle a expiré, ou la Window a changé de Key ou d'accès. Demandez-en une nouvelle à la personne qui vous l'a envoyée.",
		invite_address_internal: () =>
			"Cette Window s'ouvre aux personnes de la Cahut seulement : invitez-les par identifiant, ou passez d'abord son accès à Key, pour que chaque adresse reçoive un lien personnel.",
		invite_address_room_only: () =>
			"Cette Window s'ouvre à sa Room seulement : invitez ses membres par identifiant, ou passez d'abord son accès à Key, pour que chaque adresse reçoive un lien personnel.",
		invite_bad_address: (v) => `« ${v.to} » n'est pas une adresse e-mail : donnez une seule adresse, comme jeanne@example.com.`,
		invite_by_address: (v) =>
			`« ${v.to} » n'est pas une adresse e-mail : dans cette Cahut, qui est individuelle, invitez par adresse, à une Window avec une Key ou publique.`,
		invite_disabled: (v) => `Le compte de ${v.handle} est désactivé : cette personne ne peut pas lire la Window.`,
		invite_no_person: (v) => `Aucune personne de cette Cahut n'a l'identifiant « ${v.to} » : invitez quelqu'un d'autre par adresse e-mail.`,
		invite_not_in_room: (v) =>
			`${v.handle} n'est pas dans la Room ${v.room}, et cette Window s'ouvre à sa Room seulement : ajoutez cette personne à la Room, ou passez d'abord son accès à Interne ou à Key.`,
		key_has_spaces: "La Key commence ou finit par un espace.",
		legal_link_in_french_only: (v) => `${field(v.link)} : donnez aussi l'adresse de la page pour les autres langues.`,
		legal_link_invalid: (v) => `${field(v.link)} : donnez l'adresse d'une page, qui commence par https://, ou laissez le champ vide.`,
		library_full:
			"Cette bibliothèque est pleine : elle contient 2 000 fichiers au plus, envois en cours compris. Supprimez-en avant d'en ajouter d'autres.",
		listing_invalid: () =>
			"Donnez l'adresse de la fiche de cette Cahut dans l'annuaire de Claude, qui commence par https://claude.ai/directory/, ou laissez le champ vide.",
		key_too_long: (v) => `La Key a plus de ${plural(v.limit, "caractère", "caractères")}.`,
		key_too_short: (v) =>
			`La Key a ${plural(v.length, "caractère", "caractères")} : il lui en faut ${v.limit} au moins, ou laissez Cahut en tirer une au sort.`,
		name_empty: "Donnez un nom.",
		name_too_long: "Ce nom est trop long.",
		no_mail: "Cette Cahut n'envoie pas d'e-mail : un administrateur de la Cahut doit d'abord régler son relais, sur la page E-mail de la console.",
		no_mail_to_invite: "Cette Cahut n'envoie pas d'e-mail : donnez vous-même l'adresse de la Window, avec sa Key si elle en a une.",
		no_password_link: "Cette Cahut n'envoie pas d'e-mail : un administrateur de la Cahut peut vous donner un nouveau lien.",
		not_in_room: (v) => `Vous n'êtes pas dans la Room ${v.room} : seuls ses membres y ont accès, et les propriétaires d'une Room d'équipe peuvent vous y ajouter.`,
		password_too_long: (v) => `Le mot de passe a ${plural(v.length, "caractère", "caractères")} : utilisez-en ${v.limit} au plus.`,
		password_too_short: (v) => `Le mot de passe a ${plural(v.length, "caractère", "caractères")} : utilisez-en au moins ${v.limit}.`,
		person_disk_limit: (v) =>
			v.person === ""
				? `Vos Windows et vos fichiers occupent ${bytes(v.used)}, et y ajouter ${bytes(v.added)} dépasserait votre limite de ${bytes(v.limit)} : ${makeRoom(v)}.`
				: `Les Windows et les fichiers ${de(v.person)} occupent ${bytes(v.used)}, et y ajouter ${bytes(v.added)} dépasserait la limite de chaque personne, ${bytes(v.limit)} : ${makeRoom(v)}.`,
		room_name_invalid: (v) =>
			`« ${v.name} » ne peut pas être le nom d'une Room : utilisez de 1 à 63 lettres minuscules, chiffres et tirets, en commençant et en finissant par une lettre ou un chiffre.`,
		room_name_reserved: (v) => `Le nom « ${v.name} » est réservé : il nomme une page de chaque Cahut.`,
		room_name_taken: (v) => `Le nom « ${v.name} » est déjà pris, par une Room ou une personne : choisissez-en un autre.`,
		room_name_unavailable: (v) => `Le nom « ${v.name} » n'est pas disponible : choisissez-en un autre.`,
		room_name_yours: (v) => `Vous avez déjà une Room « ${v.name} » : choisissez un autre nom.`,
		report_decided: (v) => `Le signalement ${v.report} est déjà tranché : il n'attend plus.`,
		report_note_too_long: (v) => `Limitez la note à ${plural(v.limit, "caractère", "caractères")}.`,
		room_needs_an_owner: (v) => `La Room ${v.room} a besoin d'un propriétaire : rendez d'abord une autre personne propriétaire.`,
		room_not_found: (v) => `Il n'y a pas de Room « ${v.room} » parmi les vôtres : elle a peut-être été supprimée, ou vous n'en faites plus partie.`,
		server_account_disabled: "Ce compte est désactivé : un autre administrateur du serveur peut le réactiver.",
		server_activation_link_gone:
			"Ce lien d'activation est inconnu, déjà utilisé ou expiré : demandez-en un nouveau à un autre administrateur du serveur, ou lancez cahut admin link sur le serveur.",
		session_ended: "Votre session a pris fin : reconnectez-vous.",
		setup_done: (v) => `La Cahut ${de(v.domain)} a déjà des personnes : connectez-vous à sa console.`,
		setup_link_gone: "Ce lien de premier démarrage ne fonctionne plus : il a servi, il a expiré, ou il est pour une autre adresse.",
		share_link_end_past: (v) => `Cette fin est passée : un lien de partage finit entre maintenant et le ${when(v.latest)}.`,
		share_link_ended: () => "Ce lien de partage a déjà pris fin : il n'ouvre plus rien.",
		share_link_label: (v) => `Écrivez l'étiquette sur une ligne, en ${plural(v.limit, "caractère", "caractères")} au plus.`,
		share_link_openings: (v) => `Donnez un nombre de lecteurs de 1 à ${v.limit}, ou aucun pour un nombre sans limite.`,
		share_link_public: () => "Cette Window est publique : son adresse permanente l'ouvre à tous. Copiez plutôt ce lien.",
		share_link_too_long: (v) => `Un lien de partage dure 30 jours au plus : donnez une fin avant le ${when(v.latest)}.`,
		skill_admins_only: "Seuls les administrateurs de cette Cahut écrivent ses skills : écrivez celui-ci parmi les vôtres.",
		skill_has_scripts: (v) =>
			`« ${v.path} » est sous scripts/, et un skill d'une Cahut ne contient pas de scripts : certaines IA les exécuteraient sur l'ordinateur de chaque personne. Retirez scripts/, et dites dans le SKILL.md quoi faire à la place.`,
		skill_header_invalid: () =>
			"L'en-tête du SKILL.md n'est pas valable : il s'ouvre sur une ligne ---, donne name et description, chacun sur sa ligne, puis se ferme sur une ligne ---.",
		skill_name_differs: "Le nom dans l'en-tête du SKILL.md n'est pas celui de ce skill : gardez son nom, ou écrivez un nouveau skill sous l'autre.",
		skill_name_invalid:
			"Ce ne peut pas être le nom d'un skill : utilisez de 1 à 64 lettres minuscules, chiffres et tirets, comme charte-acme, sans tiret au début, à la fin ni deux de suite.",
		skill_name_reserved: "Le nom cahut est réservé au skill du plugin pour Claude : donnez un autre nom à votre skill.",
		skill_not_found: "Il n'y a pas de skill de ce nom que vous puissiez lire : il a peut-être été supprimé.",
		skill_path_conflict: (v) =>
			`« ${v.path} » se heurte à un autre fichier du skill : donnez chaque fichier une fois, quelle que soit sa casse, et jamais un fichier là où va un dossier.`,
		skill_path_invalid: (v) =>
			`« ${v.path} » ne peut pas être le chemin d'un fichier d'un skill : utilisez un chemin relatif comme references/deck.md, avec / entre les dossiers, sans partie qui commence par un point, et autre que SKILL.md.`,
		skill_scope_individual: "Cette Cahut est individuelle, et n'a pas de skills de la Cahut : écrivez le skill parmi les vôtres.",
		skill_too_large: "Ce skill est trop gros : un SKILL.md fait 64 Kio au plus, chacun de ses fichiers 2 Mio, et un skill 100 fichiers et 4 Mio en tout.",
		skill_too_many: "Il y a déjà 50 skills ici, le maximum : supprimez-en un avant d'en ajouter un autre.",
		skill_zip_invalid: () =>
			"Ce n'est pas le zip d'un skill : il contient un SKILL.md à sa racine ou dans un seul dossier, comme les clients d'IA les exportent, sans lien ni chemin qui en sorte.",
		tag_invalid: (v) => `« ${v.tag} » ne peut pas être un tag : utilisez de 1 à 32 lettres, chiffres et tirets, comme q3-bilan.`,
		tags_too_many: (v) => `${v.count} tags, et une Window en porte ${v.limit} au plus : retirez-en.`,
		title_empty: "Le titre est vide : donnez-en un.",
		title_too_long: "Le titre est trop long : raccourcissez-le.",
		too_many_attempts_from_address: "Trop de tentatives depuis cette adresse : patientez une minute.",
		too_many_invitations: (v) =>
			`Vous et vos IA avez envoyé ${plural(v.sent, "invitation", "invitations")} ces dernières 24 heures, et ${v.limit} est le maximum : envoyez les autres plus tard.`,
		too_many_refused_sign_ins: (v) =>
			`Trop de connexions refusées pour ce compte : réessayez dans ${plural(v.minutes, "minute", "minutes")}.`,
		too_many_share_links: (v) =>
			`Cette Window a ${v.limit} liens de partage actifs, le maximum : retirez-en un avant d'en créer un autre.`,
		too_many_share_links_today: (v) =>
			`Vous et vos IA avez créé ${plural(v.made, "lien de partage", "liens de partage")} ces dernières 24 heures, et ${v.limit} est le maximum : créez les autres plus tard.`,
		too_many_sign_ins_at_once: "Trop de connexions en même temps : réessayez dans quelques secondes.",
		upload_ended:
			"Cet envoi a pris fin : il a été annulé, il est resté trop longtemps en attente, ou le fichier qu'il devait remplacer a été supprimé. Envoyez de nouveau le fichier.",
		upload_incomplete: () => "Ce fichier n'est pas arrivé en entier : réessayez.",
		upload_larger_than_announced: (v) => `Ce fichier dépasse la taille annoncée au début de son envoi, ${bytes(v.size)} : réessayez.`,
		upload_link_ended: "Ce lien ne fonctionne plus : demandez-en un nouveau à la personne ou à l'IA qui vous l'a donné.",
		upload_link_full:
			"Ce lien accepte 200 fichiers et 2 Go en tout, et ce fichier va au-delà : demandez-en un nouveau à la personne ou à l'IA qui vous l'a donné.",
		upload_link_no_room: "Il n'y a plus de place pour ce fichier là où il va. Les membres de sa Room peuvent en faire, depuis la console.",
		window_name_invalid: (v) =>
			`« ${v.name} » ne peut pas être le nom d'une Window : utilisez de 1 à 63 lettres minuscules, chiffres et tirets, en commençant et en finissant par une lettre ou un chiffre.`,
		window_author_only: (v) => `Seule la personne qui a publié cette Window, ${v.author}, peut la garder pour elle.`,
		window_name_taken: (v) => `Le nom « ${v.name} » est déjà pris dans la Room ${v.room}, par une Window ou une Window à la corbeille : choisissez-en un autre.`,
		window_without_author: () =>
			"Cette Window n'a plus d'auteur depuis la suppression de la personne pour qui elle a été publiée : elle s'ouvre à sa Room, à sa Cahut, à une Key ou au public.",
		window_withdrawn: (v) =>
			`Les modérateurs de cette Cahut ont retiré ${v.room}/${v.window} : rien n'y change jusqu'à ce qu'ils la remettent en ligne. Leur raison : ${v.reason}`,
		window_withdrawn_by_host: (v) =>
			`Les administrateurs du serveur ont retiré ${v.room}/${v.window} : eux seuls changent sa raison ou la remettent en ligne.`,
		withdrawal_reason_invalid: (v) =>
			`Donnez la raison du retrait, en ${plural(v.limit, "caractère", "caractères")} au plus : les membres de la Room de la Window la lisent.`,
		wrong_current_password: "Le mot de passe actuel est incorrect.",
		wrong_handle_or_password: "Identifiant ou mot de passe incorrect.",
	},
});

/**
 * Says the refusal of code with its values, in the language of the console,
 * or returns undefined for a code that the console does not know.
 */
export function say(code: string, values: unknown): string | undefined {
	if (!Object.hasOwn(said, code)) {
		return undefined;
	}
	const s = said[code as keyof Sentences];
	return typeof s === "function" ? (s as (v: unknown) => string)(values) : s;
}
