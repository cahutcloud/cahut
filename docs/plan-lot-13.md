# Cahut · Plan du lot 13 : la bibliothèque de fichiers

22 décembre 2026 · Olivier Durand · Accepté

> Pour les agents : ce plan s'exécute tâche par tâche, avec `superpowers:subagent-driven-development` ou `superpowers:executing-plans`. Les étapes se cochent (`- [ ]`).

## En bref

**But.** Une personne envoie ses photos, ses vidéos et ses PDF à sa Cahut sans passer par MCP, et ses IA les placent dans ses Windows.

- Chaque Room a une bibliothèque. On y envoie des fichiers depuis l'écran « Files » de la console, ou par un lien que l'IA donne dans la conversation.
- L'IA place un fichier par son nom, avec `from_file`, et voit les photos en petit quand elle le demande.
- Une mise à jour de Window ne donne plus que ce qui change.

**Architecture.**
- Un paquet nouveau, `internal/library` : les contenus sur le disque, les envois par morceaux, les opérations des fichiers, le lien d'envoi, les miniatures, la position GPS.
- `internal/window` compose une version à partir de la précédente, et y place les fichiers de la bibliothèque par lien physique. Il importe `library`, qui ne l'importe pas.
- `internal/web` reçoit les octets et sert les fichiers à la console. La console gagne un écran « Files » et la page du lien.

**Outils.** Go et la bibliothèque standard, `golang.org/x/image` et `golang.org/x/text`, déjà dépendances directes. Preact et Vite tels qu'ils sont. Aucune dépendance nouvelle.

**Spec.** L'[ADR 66](adr/0066-an-update-gives-what-changes.md) pour la mise à jour partielle, et l'[ADR 67](adr/0067-a-library-of-files-in-each-room.md) pour la bibliothèque. Ils font foi.

Le lot compte huit pull requests et deux releases : **1.5.0** après la PR 2, **1.6.0** à la fin. `main` reste utilisable après chacune, mais aucune release ne part entre la PR 3 et la PR 7.

**Fin de lot**, sur la préproduction :

1. Dans claude.ai puis ChatGPT, « Fais un site avec mes photos ». L'IA donne un lien, 20 photos partent d'un téléphone en moins d'une minute, et le site les montre avec des légendes justes.
2. Une vidéo de 300 Mo part de la console, le Wi-Fi est coupé une minute, l'envoi reprend où il en était.
3. Claude Code envoie les images d'un dossier avec `curl`, sans une ligne de base64 dans le Logbook.
4. Ajouter une photo à un site de dix fichiers : l'appel de l'IA ne contient que la page qui change et un `from_file`.
5. Un lecteur sans compte n'ouvre aucun fichier de la bibliothèque qui n'est pas placé.

---

## Point de départ

Sur origin/main du 22 décembre 2026 (`749d1e3`), release 1.4.1 :

- **`update_window`** remplace tout : `update` appelle `decode(in.Files, …)`, puis `writeFiles` dans un dossier neuf, `Dir(id, version)` ([window.go](../internal/window/window.go), [files.go](../internal/window/files.go)).
- **La liste des outils** pèse 45 370 octets avec un catalogue plein. Son test refuse 48 452 octets et plus (`48<<10-700`, `TestToolListWithAFullCatalog`). Un essai de tous les champs de ce lot, `list_files` compris, donne **47 340 octets** : 1 112 de marge.
- **Les instructions MCP** : claude.ai n'en garde que 2 048 caractères, et `TestInstructionsStartWithWhatToPublish` tient les 512 premiers.
- **Une opération `Visitors`** est limitée par adresse à 10 appels, puis un toutes les 6 secondes ([api.go](../internal/web/api.go)) : trop peu pour 20 photos.
- **`ReadTimeout`** vaut 5 minutes par requête ([web.go](../internal/web/web.go)).
- **`disk()` et `UseOf`** ([settings.go](../internal/settings/settings.go)) additionnent les tailles inscrites en base.
- **Le type d'une vidéo `.mov`** vient des fichiers du système : Go ne connaît que `.mp4`. Sans `/etc/mime.types`, une `.mov` serait servie en `application/octet-stream` avec `nosniff`, donc illisible.
- **La console** n'admet pas de média `blob:` (`default-src 'self'`), dont la première image d'une vidéo a besoin. Elle n'a pas de tests JavaScript : ses tâches se vérifient dans un navigateur.
- **Numéros libres** : ADR 66 et 67, migration `0040`.
- **Préalable, fait** : après un retour en arrière, un lecteur qui revient reçoit la bonne version (#331). Une version qui garde des fichiers plus anciens, puis une photo de la bibliothèque, rendent ce cas courant.

## Contraintes communes

- Les conventions de [CLAUDE.md](../CLAUDE.md) : tout passe par le registre ; chaque opération a un `Title` ; un refus que les personnes rencontrent a un code (ADR 37), dit dans les deux langues ; le Logbook ne garde ni contenu, ni lien, ni texte d'un `edits`.
- **Tailles en décimal**, comme l'affiche la console : 500 Mo font 500 000 000 octets.

| Constante de `internal/library` | Valeur |
| --- | --- |
| `MaxFile`, un fichier | 500 000 000 octets |
| `MaxFiles`, une bibliothèque, envois en cours compris | 2 000 |
| `UploadTTL`, un envoi abandonné | 24 heures |
| `StalledAfter`, un envoi muet qui cède sa place | 10 minutes |
| `LinkTTL`, un lien | 1 heure |
| `LinkFiles` et `LinkBytes`, par lien | 200 et 2 000 000 000 octets |
| `PartSize`, un morceau | 8 Mio |
| `ThumbSide`, le grand côté d'une miniature | 640 pixels |
| `MaxPixels`, au-delà pas de miniature | 50 000 000, et 200 Mo une fois décodés |
| `MaxShown`, aperçus par appel | 10 |

- Une photo est réduite à 2 560 pixels dans le navigateur. Une Window garde 500 fichiers et 32 Mio, sans compter dans les 32 Mio ceux de la bibliothèque.
- Après chaque changement d'opération : `make console-types` et `make docs-reference`. Chaque PR qui touche la liste des outils donne son poids mesuré. Si elle dépasse, on raccourcit des descriptions, on ne relève pas la borne.
- `make check` vert avant chaque push ; ses trois parties, `make lint`, `make vuln` et `make test`, se lancent en parallèle. Commits signés (`git commit -s`).
- Le code et les textes du produit en anglais. « Files » à l'écran, « Fichiers » en français. `library` ne prend pas de capitale.

## Points de vigilance

Les cinq cas que la spec laisse entendre et qui gêneraient le plus une personne. Chacun a son test, dans la tâche nommée.

1. **Vingt photos d'iPhone nommées `image.jpg`**, envoyées ensemble : toutes gardées, de `image.jpg` à `image-20.jpg` (tâche 8).
2. **Un nom accentué venu de macOS**, en Unicode décomposé : `from_file` le retrouve quand l'IA l'écrit composé (tâche 8).
3. **Un morceau coupé en route puis renvoyé** pendant que le serveur tient encore l'ancienne connexion : aucun octet en double ni perdu (tâche 7).
4. **Une image fausse, tronquée ou démesurée** : gardée, sans miniature, sans épuiser la mémoire (tâche 9).
5. **Une personne sortie de la Room, ou une IA déconnectée, pendant un envoi** : il est refusé à sa fin, depuis la console (tâche 8) comme par le lien (tâche 18).

## Découpage en pull requests

| PR | Branche | Contenu | Tâches |
| --- | --- | --- | --- |
| 1 | `claude/files-adr` | Les ADR 66 et 67, et ce plan | 1 |
| 2 | `claude/partial-update` | La mise à jour partielle, puis la release 1.5.0 | 2 à 5 |
| 3 | `claude/library-store` | La bibliothèque : table, envois, opérations, limites, suppressions | 6 à 11 |
| 4 | `claude/library-console` | L'écran « Files » | 12 et 13 |
| 5 | `claude/files-in-windows` | `from_file`, `list_files`, et la mise à jour après un remplacement | 14 à 16 |
| 6 | `claude/upload-link` | Le lien d'envoi et sa page | 17 à 19 |
| 7 | `claude/file-previews` | Les aperçus pour l'IA | 20 |
| 8 | `claude/library-docs` | La doc, le skill du plugin, la release 1.6.0 et la recette | 21 à 23 |

---

## PR 1 · Les ADR et le plan

### Tâche 1 : les ADR 66 et 67

**Fichiers.** Créer `docs/adr/0066-an-update-gives-what-changes.md`, `docs/adr/0067-a-library-of-files-in-each-room.md` et `docs/plan-lot-13.md`. Modifier la table de [docs/adr/README.md](adr/README.md) et la phrase des ADR dans [CLAUDE.md](../CLAUDE.md).

- [ ] Vérifier sur origin/main que 66, 67 et `0040` sont libres.
- [ ] Écrire l'ADR 66, qui remplace en partie l'ADR 19.
- [ ] Écrire l'ADR 67. Il dit aussi :
  - renommer, remplacer et supprimer un fichier sont réservés aux personnes, une exception à « One API » ;
  - les morceaux d'un envoi ne passent pas par le registre : rien n'entre dans la bibliothèque avant `finish_upload`, qui y passe ;
  - les aperçus vont chez le fournisseur de l'IA ;
  - il étend l'ADR 30, dont le disque compte les fichiers une fois.
- [ ] **Commiter** : *Decide partial updates and the library of files.*

---

## PR 2 · La mise à jour partielle

### Tâche 2 : composer une version

**Fichiers.** Créer `internal/window/compose.go` et `compose_test.go`. Modifier `files.go` et `window.go`.

**Interfaces.** Produit :

```go
// Edit changes text inside a file that stays.
type Edit struct {
	Path    string `json:"path"`
	Find    string `json:"find" jsonschema:"exact text, which the file holds once"`
	Replace string `json:"replace,omitempty" jsonschema:"the text that takes its place; without it, the text goes"`
	All     bool   `json:"all,omitempty" jsonschema:"change every occurrence"`
}

// decoded gains: size int64; kept bool, for a file linked from the version before.
type composed struct {
	files                        []decoded // every file of the version, by path
	size                         int64
	copied                       []string  // from skills, for the Logbook
	wrote, edited, removed, kept int
}

func (s *Service) compose(id int64, version int, files []File, edits []Edit, remove []string, from copier) (composed, error)
func checkWhole(files []decoded) error // the rules of a whole version, taken out of decode
func (s *Service) writeVersion(id int64, version, from int, files []decoded) error
```

- [ ] **Écrire les tests** dans `compose_test.go`. Une Window a `index.html` (`<h1>Q3</h1><p>Q3</p>`), `css/a.css` et `img/a.png`. Un tableau de cas, chaque refus enveloppant `ErrInvalid` et contenant le texte donné :

| Appel | Attendu |
| --- | --- |
| `files: [{b.css}]` | 4 fichiers ; `wrote` 1, `kept` 3 |
| `edits: [{index.html, "<h1>Q3", "<h1>Q4"}]` | `<h1>Q4</h1><p>Q3</p>` |
| `edits: [{index.html, "Q3", "Q4", all}]` | les deux changent |
| `edits: [{index.html, "Q3", "Q4"}]` | `edit 1: "index.html" holds the text to find 2 times: give more text around it, or set all` |
| `edits: [{index.html, "Q9", "Q4"}]` | `edit 1: "index.html" does not hold the text to find` |
| `edits: [{x.html, "a", "b"}]` | `edit 1: the Window has no file "x.html"` |
| `edits: [{img/a.png, "a", "b"}]` | `edit 1: "img/a.png" is not a text file: give it whole in files` |
| `remove: ["css/a.css"]` | 2 fichiers ; `removed` 1 |
| `remove: ["index.html"]` | `index.html is missing` |
| `remove: ["none.css"]` | `the Window has no file "none.css" to remove` |
| `css/a.css` dans `files` et dans `remove` | `"css/a.css" is in files and in remove: name it once` |
| `files: [{CSS/a.css}]` | `"CSS/a.css" and "css/a.css" differ by their case alone` |
| 498 fichiers de plus | `501 files, more than the 500 allowed` |
| 501 `edits` | `501 edits, more than the 500 allowed` |

- [ ] **Écrire** `TestUpdateLinksTheFilesThatStay` : après une mise à jour de `index.html`, `os.SameFile` est vrai pour `img/a.png` des deux versions, et faux pour `index.html`. L'ancienne version garde son texte.
- [ ] Lancer `go test ./internal/window -run 'Compose|UpdateLinks'` : échec, `compose` n'existe pas.
- [ ] **Implémenter.** Les `edits` s'appliquent dans l'ordre, chacun sur ce que laisse le précédent. Un fichier est du texte selon `isText` et `utf8.Valid`. `writeVersion` lie avec `os.Root.Link` sur le dossier de la Window, et copie quand le lien échoue. `publish` passe par `decode`, qui appelle `checkWhole`.
- [ ] `go test ./internal/window` passe. **Commiter** : *Make a version of a Window from the one before.*

### Tâche 3 : `update_window` prend ce qui change

**Fichiers.** Modifier `internal/window/window.go` et `window_test.go`, [skills_test.go](../internal/web/skills_test.go).

**Interfaces.** Consomme `compose` et `writeVersion`. `UpdateInput` devient :

```go
Files       []File       `json:"files,omitempty" jsonschema:"files to add or replace, as for publish_window; the others stay"`
Edits       []Edit       `json:"edits,omitempty" jsonschema:"changes to the text of files that stay, in order"`
Remove      []string     `json:"remove,omitempty" jsonschema:"paths of files to take away"`
Declaration *Declaration `json:"declaration,omitempty" jsonschema:"what the pages do, given whole; it stays when absent"`
```

La description commence par : `Publish a new version of a Window of this Cahut: give only what changes, every other file stays.`

- [ ] **Écrire les tests** :
  - `TestUpdateKeepsTheDeclaration` : sans `declaration`, la version garde celle d'avant, données comprises, sans migration ni Knock ;
  - `TestUpdateWithNothingToChange` : un titre seul est refusé avec `give files, edits, remove or a declaration; retitle_window changes a title, a description or tags` ;
  - `TestUpdateAfterRollback` : la version suivante part de celle que le retour en arrière a remise ;
  - `TestUpdateOfAWindowWithoutDeclaration` : une version sans déclaration en base est refusée, comme aujourd'hui ;
  - `TestUpdateSearchesTheFilesThatStay` : un mot d'une page gardée se retrouve avec `list_windows` ;
  - `TestUpdateLogsWhatItDid` : le détail finit par `1 written, 1 edited, 1 removed, 7 kept`.
- [ ] Les lancer : échec.
- [ ] **Implémenter** dans `update`. `textOf` lit sur le disque les pages gardées.
- [ ] `TestToolListWithAFullCatalog` passe, et la description de la PR donne son poids. **Commiter** : *Take only what changes in update_window.*

### Tâche 4 : lire quelques fichiers

**Fichiers.** Modifier `internal/window/window.go`, `files.go`, `window_test.go`.

**Interfaces.** `GetInput` gagne `Paths []string`, décrit `return the content of these files only`. `const MaxContent = 4 << 20`.

- [ ] **Écrire** `TestGetWindowPaths` : `paths: ["css/a.css"]` rend ce seul contenu, et la liste des autres sans le leur ; `include_content` rend les textes et pas `img/a.png`, que `paths: ["img/a.png"]` rend en base64 ; un chemin absent enveloppe `ErrNotFound` ; 5 Mio de contenus sont refusés avec `name fewer files in paths`.
- [ ] Le lancer, échec ; implémenter ; `go test ./internal/window` passe.
- [ ] **Commiter** : *Read some files of a Window by their path.*

### Tâche 5 : ce que les textes disent, et la 1.5.0

**Fichiers.** Modifier `internal/web/mcp.go`, `plugins/cahut/skills/cahut/SKILL.md` et `plugin.json` (0.12.0), et dans les docs `concepts/rooms-and-windows.md`, `start/can-and-cannot.md`, `connect/publish.md`.

- [ ] Les instructions MCP disent : `To change a Window, give update_window only what changes, at the same address; rollback_window goes back to the previous one.` Le skill du plugin et les trois pages cessent de demander tous les fichiers.
- [ ] `go test ./internal/web ./plugins/...`, `make docs-reference` et `make sites` passent. **Commiter** : *Tell AIs to give only what changes.*
- [ ] Après la fusion, pousser le tag `v1.5.0`. Le brouillon est vérifié (signature, sommes, binaires), publié, puis installé en préproduction et en production avec `sudo /usr/local/bin/cahut update`.

---

## PR 3 · La bibliothèque

### Tâche 6 : la table et les contenus

**Fichiers.** Créer `internal/store/migrations/cahut/0040_library.sql`, `internal/library/{library,content,content_test}.go`, `internal/disk/disk.go`. Modifier `internal/window/files.go`, `internal/window/window_test.go` et `internal/reference/mcp.go`, dont `MinFreeSpace` et `checkSpace` passent dans `internal/disk`, ainsi que `internal/cahut/cahut.go`.

**Interfaces.** La migration, dont dépend tout le lot :

```sql
-- What the files hold, each once on the disk, at library/<uid>. A file, an
-- upload or a version of a Window keeps it; without any, it goes.
CREATE TABLE library_contents (
  id          INTEGER PRIMARY KEY AUTOINCREMENT, -- never given again: signed addresses name it
  uid         TEXT NOT NULL UNIQUE,
  size        INTEGER NOT NULL,              -- as announced, until the upload ends
  type        TEXT NOT NULL,
  width       INTEGER, height INTEGER, duration_ms INTEGER,
  thumbnail   INTEGER NOT NULL DEFAULT 0 CHECK (thumbnail IN (0, 1)), -- at library/<uid>.thumb
  warning     TEXT NOT NULL DEFAULT '' CHECK (warning IN ('', 'heic', 'hevc')),
  located     INTEGER NOT NULL DEFAULT 0 CHECK (located IN (0, 1)), -- it may still say where it was taken
  created_at  TEXT NOT NULL
) STRICT;

CREATE TABLE library_files (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  room_id     INTEGER NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
  name        TEXT NOT NULL,
  name_key    TEXT NOT NULL,                 -- composed and in lowercase
  content_id  INTEGER NOT NULL REFERENCES library_contents (id),
  added_by    INTEGER REFERENCES users (id) ON DELETE SET NULL,
  client      TEXT NOT NULL DEFAULT '',      -- the AI whose link brought it
  link        TEXT NOT NULL DEFAULT '',      -- the number of that link
  changed_at  TEXT NOT NULL,
  UNIQUE (room_id, name_key)
) STRICT;

CREATE TABLE library_uploads (
  hash          BLOB PRIMARY KEY,            -- of what the sender holds
  content_id    INTEGER REFERENCES library_contents (id), -- NULL once it ended
  file_id       INTEGER REFERENCES library_files (id) ON DELETE CASCADE, -- what it became, to end again
  room_id       INTEGER NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
  user_id       INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  name          TEXT NOT NULL,
  replaces      INTEGER REFERENCES library_files (id) ON DELETE CASCADE,
  originals     INTEGER NOT NULL CHECK (originals IN (0, 1)),
  token_id      INTEGER, connection_id INTEGER, client TEXT NOT NULL DEFAULT '',
  link          TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL
) STRICT;

-- The files of the library that a version of a Window shows.
CREATE TABLE window_files (
  window_id   INTEGER NOT NULL,
  number      INTEGER NOT NULL,
  path        TEXT NOT NULL,
  content_id  INTEGER NOT NULL REFERENCES library_contents (id),
  file_id     INTEGER REFERENCES library_files (id) ON DELETE SET NULL,
  PRIMARY KEY (window_id, number, path),
  FOREIGN KEY (window_id, number) REFERENCES window_versions (window_id, number) ON DELETE CASCADE
) STRICT;
```

Elle ajoute un index sur chaque `content_id` et sur `window_files (file_id)`.

```go
package library

type Service struct{ /* dir, base, console, key */ }
func NewService(dir, base, console string, key []byte) *Service // dir: <cahut>/library
func (s *Service) Register(r *operation.Registry)
func (s *Service) Collect(ctx context.Context, c *operation.Call) error
func (s *Service) Forget(ctx context.Context, db *store.DB, now time.Time) (int, error)

package disk
const MinFreeSpace = 1 << 30
var Free = func(dir string) (int64, error) // replaced by tests, as freeSpace is today
func Check(dir string, size int64) error
```

`key` vient de `secret(ctx, db, "library")`.

- [ ] **Écrire les tests** : `TestCollect` crée un contenu gardé par un fichier, un par un envoi, un par une version, un par personne ; seul le dernier quitte la base et le disque, et rien ne part si l'appel échoue ensuite. `TestForget` efface un envoi de 25 heures et un fichier orphelin du disque du même âge, et garde ceux de 23 heures.
- [ ] Les lancer : échec.
- [ ] **Implémenter.** `Collect` supprime avec `RETURNING uid` les contenus que les trois tables ne citent plus, et leurs fichiers dans `AfterCommit`. `Forget` tourne chaque heure, dans `watchNotices` ([web.go](../internal/web/web.go)).
- [ ] `library` enregistre avec `mime.AddExtensionType` : `.mov` en `video/quicktime`, `.m4v` en `video/mp4`, `.heic` et `.heif` en `image/heic`. `TestTypesOfMedia` le vérifie.
- [ ] `make check` passe. **Commiter** : *Keep the contents of files in each Cahut.*

### Tâche 7 : recevoir un fichier par morceaux

**Fichiers.** Créer `internal/library/upload.go` et `upload_test.go`, `internal/web/upload.go` et `upload_test.go`. Modifier `web.go`, `api.go`, `operation.go`.

**Interfaces.** Trois opérations `PeopleOnly` ; la première demande une session, les deux autres sont `Visitors`, avec `Secret: "the upload"` : le secret de l'envoi en ouvre l'accès, et elles agissent au nom de sa personne (`Identify`).

```go
type StartInput struct {
	Room      string `json:"room,omitempty"`    // the personal Room when empty
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	Originals bool   `json:"originals,omitempty"`
	Replace   string `json:"replace,omitempty"` // a file, as room/name
}
type Started struct {
	Upload string `json:"upload"`    // the secret of the upload
	Part   int64  `json:"part_size"`
}
type FinishInput struct {
	Upload   string  `json:"upload"`
	Width    int     `json:"width,omitempty"`    // of a video, as the browser reads them
	Height   int     `json:"height,omitempty"`
	Duration float64 `json:"duration,omitempty"` // seconds
}
type Added struct {
	File
	Outdated []string `json:"outdated,omitempty"` // Windows that show what a replacement replaced
}
// start_upload: StartInput → Started. finish_upload: FinishInput → Added.
// cancel_upload: {upload} → {}.

func (s *Service) Receive(ctx context.Context, db *store.DB, upload string, offset int64, body io.Reader) (received int64, err error)
func (s *Service) Received(ctx context.Context, db *store.DB, upload string) (int64, error)
func (s *Service) ReceiveThumbnail(ctx context.Context, db *store.DB, upload string, body io.Reader) error // 512 KiB at most
var ErrOffset, ErrBusy error // both answered 409, with {"received": n}
```

Les routes, sans session, limitées par adresse (2 000 appels, puis dix par seconde : 200 photos en font 600) :

| Route | Rôle |
| --- | --- |
| `PUT /-/upload-part/{upload}?offset=N` | Ajoute les octets à la fin, rend `{"received": n}` |
| `GET /-/upload-part/{upload}` | Rend `{"received": n}`, pour reprendre |
| `PUT /-/upload-part/{upload}/thumbnail` | La première image d'une vidéo, en JPEG |

`operation.Op` gagne `Secret string` : ce que tient un visiteur pour appeler l'opération sans se connecter, comme « the upload link ». Une telle opération, appelée pour chaque fichier, est limitée avec ces routes et non avec les connexions. Refusée avant d'avoir nommé quelqu'un, elle n'écrit rien au Logbook : sans cela, un secret inventé y ajouterait des centaines de milliers de lignes par jour.

- [ ] **Écrire les tests** :
  - `TestUploadInParts` : 20 Mio en trois morceaux, puis `finish_upload` ; le fichier du disque a la même empreinte SHA-256 ;
  - `TestUploadResumes` : un corps coupé après 3 Mio, puis `GET` rend `3145728`, puis la suite ; même empreinte ;
  - `TestUploadRefusesAnotherOffset` : `offset` 0 ou 4 Mio quand 3 Mio sont là donne 409 et `3145728` ;
  - `TestUploadHasOneWriter` : un second `PUT` pendant le premier donne 409, et le premier s'achève ;
  - `TestUploadStopsAtItsSize` : un octet de trop est refusé et n'est pas écrit ;
  - `TestFinishTooEarly` : `1048576 of 3145728 bytes received: send the rest, then finish again`, et l'envoi reste ;
  - `TestUploadOutlivesTheReadTimeout` : avec un délai de 200 ms et un corps d'une seconde qui avance, tout arrive ; un corps qui se tait est coupé. En HTTP/1.1 et en HTTP/2 ;
  - `TestUploadHoldsNoWriteConnection` : `create_room` répond pendant qu'un morceau arrive ;
  - `TestUploadsLeaveTheDiskItsSpace` : avec 1,3 Gio libres, deux envois de 200 Mo annoncés ensemble ne descendent pas sous 1 Gio : le morceau de trop est refusé ;
  - `TestFinishTwice` : le second `finish_upload` du même envoi rend le même fichier, et la bibliothèque n'en a qu'un ;
  - `TestMadeUpUploadsAreNotLogged` : un secret inventé est refusé avec `upload_ended`, sans entrée au Logbook.
- [ ] Les lancer : échec.
- [ ] **Implémenter.** Les octets reçus sont la taille du fichier sur le disque, sans écriture en base. `http.ResponseController.SetReadDeadline` repousse la limite d'une minute à chaque lecture qui avance. `start_upload` vérifie le disque libre (`disk.Check`) sur la taille annoncée, et `Receive` tous les 8 Mio reçus, d'où qu'ils viennent. Un envoi n'a qu'un écrivain à la fois, morceaux et `finish_upload` compris : le verrou se prend et se rend à l'intérieur de `Prepare`, puis d'`AfterCommit`, jamais de l'un à l'autre, puisque le registre n'appelle rien quand la transaction ne s'ouvre pas ; qui le reprend relit d'abord la ligne de l'envoi. Un envoi terminé garde sa ligne, sans contenu, jusqu'à ce que `Forget` l'efface ; un envoi en cours est donc une ligne dont `content_id` n'est pas nul, et seul lui compte dans les limites.
- [ ] `go test ./internal/library ./internal/web` passe. **Commiter** : *Receive files in parts, and resume them.*

### Tâche 8 : les fichiers d'une Room

**Fichiers.** Créer `internal/library/files.go`, `names.go`, `refusals.go`, `files_test.go`. Modifier `refusals.ts`, `internal/room/room.go`.

**Interfaces.**

```go
type File struct {
	File     string    `json:"file" jsonschema:"its Room and its name, as from_file takes it"`
	Type     string    `json:"type"`
	Size     int64     `json:"size"`
	Width    int       `json:"width,omitempty"`
	Height   int       `json:"height,omitempty"`
	Duration float64   `json:"duration,omitempty" jsonschema:"seconds"`
	Warning  string    `json:"warning,omitempty" jsonschema:"heic or hevc: most browsers do not show it"`
	Located  bool      `json:"located,omitempty" jsonschema:"it may still say where it was taken"`
	Changed  time.Time `json:"changed_at"`
	Windows  []string  `json:"windows,omitempty" jsonschema:"the Windows that show it"` // filled by task 14
}
// list_files: ListInput{Room, Query string; Limit int} → List{Files []File; Total int; Size int64}
// rename_file: {file, name} → File. delete_file: {file} → DeletedFile{File string; Freed bool}

func cleanName(name string) string // never refuses: it makes a name that a Window takes
func freeName(ctx context.Context, tx *sql.Tx, room int64, name string) (string, error)
func Find(ctx context.Context, c *operation.Call, ref string) (Found, error)
type Found struct{ ID, Content, Size int64; UID, Name, Type string }
```

`get_room` gagne `files`, leur nombre. `list_files` est `PeopleOnly` jusqu'à la tâche 15 ; les deux autres le restent.

- [ ] **Écrire les tests** :
  - `TestTwentyPhotosOfOneName` : 20 envois de `image.jpg` terminés en même temps donnent `image.jpg` à `image-20.jpg` ;
  - `TestNamesFromMacOS` : envoyé décomposé, `équipe.jpg` se retrouve composé, et `Équipe.JPG` le trouve aussi ;
  - `TestCleanName` : `a/b\c.jpg` donne `a-b-c.jpg`, `.env` donne `env`, un nom vide donne `file`, un nom de 300 octets est coupé avant son extension ;
  - `TestOnlyMembersReachTheLibrary` : un administrateur hors de la Room, et un membre d'une autre, reçoivent `ErrForbidden` ou `ErrNotFound` sur les quatre opérations ;
  - `TestReplaceKeepsTheName` : le nom et l'identifiant restent, le contenu change ;
  - `TestUploadEndsWithItsPerson` : entre `start_upload` et `finish_upload`, la personne sort de la Room, ou est désactivée ; l'envoi est refusé, rien n'entre ni n'est remplacé ;
  - `TestLibraryIsFull` : le 2 001ᵉ envoi est refusé, avec le code `library_full` ;
  - `TestDeleteAFileThatAWindowShows` : `freed` est faux et le contenu reste ; sinon il quitte le disque ;
  - `TestLibraryLogbook` : `marketing/equipe.jpg`, sa taille, jamais le secret de l'envoi.
- [ ] Les lancer, échec ; implémenter. Le nom libre se choisit dans la transaction de `finish_upload`, avec `norm.NFC` et des minuscules pour `name_key`.
- [ ] Codes de refus : `library_full`, `file_too_large`, `upload_ended`, `file_name_taken`, `file_not_found`, chacun avec sa phrase dans les deux langues.
- [ ] `make console-types docs-reference check` passe. **Commiter** : *Keep a library of files in each Room.*

### Tâche 9 : la position, les miniatures et les formats mal lus

**Fichiers.** Créer `internal/library/location.go`, `media.go`, leurs tests, et `testdata/` avec de petits fichiers faits pour l'occasion, à une position inventée.

**Interfaces.**

```go
// StripLocation erases where a photo or a video was taken, in place, and
// returns the size of what is left.
func StripLocation(f *os.File, size int64) (int64, error)
type media struct{ Width, Height int; Thumbnail []byte; Warning string; Located bool }
func read(ctx context.Context, f *os.File, size int64) media // never fails: what it cannot read stays empty
```

`finish_upload` les appelle dans son `Prepare` ; `StripLocation` seulement sans `originals`.

- [ ] **Écrire les tests** :
  - `TestStripLocation`, un cas par format (JPEG, PNG, WebP, MP4, MOV) : la position n'est plus dans les octets, ni en EXIF, ni en XMP, ni en IPTC, ni dans les notes du fabricant, ni dans `udta`, `meta` et `uuid` (`©xyz`, `loci`, `com.apple.quicktime.location.ISO6709`) ; l'image se décode avec les mêmes pixels ; l'orientation et la date de prise de vue de la photo, celle de `mvhd` pour la vidéo, restent ;
  - `TestStripTimedMetadata` : dans une vidéo, toute piste autre que l'image (`vide`), le son (`soun`) et le minutage (`tmcd`) disparaît, comme `gpmd` d'une GoPro, `mebx` d'Apple ou les sous-titres d'un drone ; ses échantillons sont à zéro dans `mdat`, et les autres pistes gardent leurs octets ;
  - `TestLocated` : `located` est vrai pour toute image et toute vidéo que le serveur n'a pas nettoyée en entier : un HEIC, un TIFF, un DNG, un AVIF, un JPEG tronqué, une vidéo fragmentée ou aux boîtes incohérentes, gardée sans être abîmée, une vidéo dont il ne fouille pas les images (tout format autre que H.264, H.265 et Motion JPEG), un GIF qu'il ne lit pas jusqu'à sa fin, un fichier que seul son nom dit image ou vidéo, et toute photo ou vidéo envoyée avec `originals` ; faux pour celles que le serveur a nettoyées, GIF compris, pour un GIF envoyé avec `originals` qui ne contient rien à effacer, pour un SVG et pour ce qui n'est ni image ni vidéo ;
  - `TestStripLocationAfterTheImage` : un JPEG suivi d'une vidéo, comme en font les téléphones, est coupé à la fin de l'image ;
  - `TestOriginalsKeepLocation` : avec `originals`, l'empreinte est celle du fichier envoyé ;
  - `TestThumbnail` : 4 000 × 3 000 donne 640 × 480 en JPEG ; l'orientation 6 donne 480 × 640 ;
  - `TestBadImages` : un JPEG tronqué, un texte nommé `.jpg` et un PNG qui annonce 60 000 × 60 000 sont gardés sans miniature, et l'essai alloue moins de 64 Mio ;
  - `TestWarnings` : `heic` selon la marque du fichier, même nommé `.jpg` ; `hevc` pour une piste `hvc1` ou `hev1`.
- [ ] Les lancer, échec ; implémenter. On reconnaît un format à ses octets, pas à son nom. On efface sans changer les longueurs, puis on recalcule la somme de contrôle des PNG. `DecodeConfig` précède tout décodage, et un seul tourne à la fois sur le serveur. Un `finish_upload` refusé après coup se rejoue : ce qui suit l'image est d'abord mis à zéro, et le fichier n'est raccourci qu'une fois la transaction validée. La miniature d'une vidéo, reçue du navigateur, est décodée puis réécrite.
- [ ] `go test ./internal/library` passe. **Commiter** : *Erase where photos were taken, and make thumbnails.*

### Tâche 10 : montrer les fichiers à la console

**Fichiers.** Créer `internal/library/address.go`, `internal/web/files.go`, leurs tests. Modifier `internal/console/console.go`.

**Interfaces.** `preview_files` (`PeopleOnly`, `ReadOnly`) : `{files []string}`, 100 au plus → `{previews: [{file, thumbnail, open}]}`, deux adresses `GET /-/file/{capability}/{name}`, signées, valables 4 heures et liées à la session, sur le modèle de `Frame`.

- [ ] **Écrire** `TestFileOpensInTheConsole` : l'adresse s'ouvre avec `Content-Security-Policy: sandbox; …` et `nosniff` ; un HTML de la bibliothèque n'exécute rien ; une plage d'octets donne 206 ; l'adresse échoue en 404 quand la session finit, quand la personne sort de la Room, ou avec un octet changé.
- [ ] **Écrire** `TestReadersReachNoLibraryFile` : sans capacité, `/-/file/…`, `/library/…` et `/<room>/<nom>` donnent 404.
- [ ] Implémenter. La politique de la console gagne `media-src 'self' blob:`, vérifiée dans `console_test.go`.
- [ ] **Commiter** : *Show the files of a library in the console.*

### Tâche 11 : les limites et les suppressions

**Fichiers.** Modifier `internal/settings/settings.go` et `check.go`, `internal/window/purge.go`, `leave.go` et `window.go`, `usage.tsx`, `account.tsx`, `people.tsx`, `rooms.tsx`, et `internal/cahut/{limits,individual}_test.go`.

**Interfaces.** `settings.CheckFileDisk(ctx, c, roomID, added)`, dont le conseil est `delete files that no Window shows, or purge Windows from the trash`. `Usage` et `PersonUsage` gagnent `Files int64` (`files_disk`). `DeletedRoom`, `DeletedUser` et `LeavingRoom` gagnent `Files int`.

- [ ] **Écrire les tests** :
  - `TestDiskCountsAFileOnce` : 300 Mo gardés par un fichier et deux versions comptent 300 Mo, pour la Cahut comme pour la personne d'une Cahut individuelle ;
  - `TestDiskCountsUploads` : la taille annoncée d'un envoi en cours compte, et la limite est revérifiée à la fin ;
  - `TestStalledUploadsGiveWay` : avec 1 Go par personne, un envoi de 600 Mo muet depuis 10 minutes cède devant un nouveau de la même personne ; un envoi qui avance, non ;
  - `TestPhotosUntilTheLimit` : sur 20 photos, celles qui tiennent restent, et les autres disent la limite ;
  - `TestDeleteRoomTakesItsLibrary` : la base et le disque sont vidés, sauf le contenu qu'une Window d'une autre Room montre ;
  - `TestDeleteAPersonLeavesTheirFiles` : dans une Room d'équipe, leurs fichiers restent, sans auteur.
- [ ] Les lancer, échec ; implémenter. `window.NewService` prend `*library.Service` en dernier argument : `update_window`, `purge_window`, `delete_room`, `delete_user` et `delete_account` appellent `Collect`.
- [ ] L'écran d'usage montre la part des fichiers, et celui de la suppression d'un compte les compte, dans les deux langues.
- [ ] `make console-types docs-reference check` passe. **Commiter** : *Count the files of a library, and delete them with their Room.*

---

## PR 4 · L'écran « Files »

### Tâche 12 : envoyer

**Fichiers.** Créer dans `internal/console/ui/src/` : `upload.ts`, `lighten.ts`, `drop-zone.tsx`. Modifier `console.css`, et `vite.config.ts`, dont le proxy prend aussi `/-/upload-part` et `/-/file`.

**Interfaces.**

```ts
export type Target = {
	start(input: { name: string; size: number; originals: boolean }): Promise<Started>;
	finish(input: FinishInput): Promise<Added>;
	cancel(upload: string): Promise<unknown>;
};
export type Sending = { key: string; name: string; size: number; sent: number;
	state: "preparing" | "sending" | "waiting" | "done" | "failed"; error?: string; added?: Added };
export function useUploads(target: Target): { list: Sending[]; add(files: File[], originals: boolean): void; cancel(key: string): void };
export function lighten(file: File): Promise<{ body: Blob; name: string }>;
export function firstFrame(file: File): Promise<{ jpeg?: Blob; width?: number; height?: number; duration?: number }>;
export function DropZone(props: { target: Target; onAdded: (a: Added) => void }): JSX.Element;
```

- [ ] `lighten` : un JPEG de plus de 2 560 pixels est réduit, en qualité 0,85 ; un HEIC que le navigateur sait lire devient un `.jpg` ; tout autre fichier part tel quel, comme une photo que la réduction alourdirait. L'orientation est appliquée.
- [ ] `useUploads` : trois fichiers à la fois, un morceau après l'autre. Une coupure met l'envoi en `waiting`, puis `GET` donne l'octet où reprendre, avec des essais espacés de 1 à 30 secondes. Quitter la page annule les envois en cours, avec `keepalive`.
- [ ] `DropZone` accepte le dépôt, le collage et le choix, et ignore `.DS_Store`. Textes : `Drop files here, paste them, or choose files` et la case `Keep the originals`, avec `Photos are made smaller, and where they were taken is erased.` Ce que disent `Added.warning` et `Added.located` s'affiche sous le fichier, ici et donc aussi sur la page du lien, avec les textes de la tâche 13.
- [ ] Vérifier avec `make dev` et Chrome, par chrome-devtools : une photo de 12 mégapixels arrive en 2 560 pixels et sans position ; le réseau coupé au milieu d'une vidéo de 100 Mo puis rendu, l'empreinte du fichier reçu est la bonne ; avec la case cochée, elle est celle de l'original.
- [ ] **Commiter** : *Send files from the console.*

### Tâche 13 : la bibliothèque à l'écran

**Fichiers.** Créer `pages/files.tsx`. Modifier `app.tsx`, `pages/rooms.tsx` (liens Windows, Files et People en tête) et `console.css`. La route est `/files/<room>`, et non `/rooms/<room>/files`, qui est déjà la page d'une Window nommée `files`.

- [ ] L'écran suit le dessin de la partie 6 de la conception : la zone de dépôt, la recherche, les filtres All, Photos, Videos, PDF et Other, le poids total, les vignettes. `preview_files` est appelé par 100, pour ce qui est visible.
- [ ] Un fichier ouvre un panneau : le voir, `Rename`, `Replace`, `Delete`, et les Windows qui le montrent. La suppression demande confirmation : `Delete equipe.jpg for good? 2 Windows still show it, and keep it.`
- [ ] Les avertissements : `Most browsers do not show HEIC photos. Send it as a JPEG.` Un fichier `located` ajoute `It may still say where it was taken.` Pour une vidéo : `Many browsers do not play this video (HEVC). On an iPhone, choose Most Compatible in Settings, Camera, Formats.`
- [ ] Sous la zone : `Your AIs see the names of these files, and can place them in Windows.`
- [ ] Vérifier dans Chrome, dans les deux langues, en clair et en sombre, à 375 et 1 280 pixels, avec la skill `charte-graphique-cahut`. Captures dans la PR.
- [ ] `make build` passe. **Commiter** : *Show the library of each Room.*

---

## PR 5 · Les fichiers dans les Windows

### Tâche 14 : `from_file`

**Fichiers.** Modifier `internal/window/{files,compose,window}.go`. Créer `internal/window/library.go` et `library_test.go`.

**Interfaces.** Consomme `library.Find`, `Found`, `Collect` et :

```go
// Place links the content uid at dst, or copies it where the disk has no hard links.
func (s *Service) Place(uid, dst string) error
```

`File` gagne `FromFile string`, décrit `a file of a Room to show here in place of content, as list_files names it, such as marketing/team.jpg`. `decoded` gagne `content, file int64`. `FileInfo` gagne `library`, vrai pour un fichier de la bibliothèque, et `from_file`, sa référence, donnée seulement à qui lit cette bibliothèque.

- [ ] `window` donne à `library` la fonction qui dit où un fichier se voit, puisque `library` n'importe pas `window` : `func (s *Service) SetShown(func(ctx context.Context, c *operation.Call, files []int64) (map[int64][]string, error))`. `window` l'appelle dans `NewService`. Elle suit la même règle que `find` : membre de la Room, portée de l'IA, Windows que d'autres gardent pour eux exclues, corbeille exclue. `list_files` et `delete_file` s'en servent.
- [ ] **Écrire les tests** :
  - `TestFilesNameOnlyWindowsInReach` : une IA limitée à `marketing` ne lit pas le nom d'une Window d'une autre Room qui montre `marketing/team.jpg` ; un membre des deux le lit ;
  - `TestReferencesAreForReadersOfTheLibrary` : `get_window` dit `library` à tous les membres de la Room de la Window, et `from_file` seulement à ceux de la Room du fichier ;
  - `TestPlaceAFile` : la page et la photo s'ouvrent au lecteur de la Window, `os.SameFile` est vrai avec le contenu ;
  - `TestPlaceAFileOfAnotherRoom` : depuis la Room personnelle vers une Room d'équipe, oui ; d'une Room où la personne n'est pas, ou hors de la portée de l'IA, `ErrNotFound` ;
  - `TestLibraryFilesDoNotCountInAWindow` : 40 Mio de bibliothèque et 1 Mio de pages passent ; `size` vaut 1 Mio ;
  - `TestAPageKeepsAFileDeletedFromTheLibrary` : après `delete_file`, la photo s'ouvre, et `update_window` la garde ;
  - `TestReplacingLeavesWindowsAsTheyAre` : après un remplacement, la Window sert toujours l'ancienne photo ;
  - `TestReturningReaderSeesAnOlderPhoto` : une mise à jour met une photo plus ancienne que celle d'avant ; un lecteur qui revient avec ses en-têtes de cache reçoit 200 et la nouvelle ;
  - `TestEditsAndPathsLeaveLibraryFiles` : `edits` sur un tel fichier est refusé, et `paths` rend sa référence sans contenu ;
  - `TestOneSourceForAFile` : `file "a.jpg": give one of content, from_skill and from_file`.
- [ ] Les lancer, échec ; implémenter. Les lignes de `window_files` des fichiers gardés se recopient d'une version à l'autre. Le Logbook dit `2 from the library`, sans leurs noms.
- [ ] `go test ./internal/window ./internal/web` passe. **Commiter** : *Place files of a library in Windows.*

### Tâche 15 : `list_files` pour les IA

**Fichiers.** Modifier `internal/library/files.go`, `internal/web/skills_test.go` et `mcp.go`.

**Interfaces.** `list_files` cesse d'être `PeopleOnly` et reste `ReadOnly`. Titre `List the files of a Room`. Description : `List the photos, videos, PDFs and other files that people sent to a Room of this Cahut, the latest first, to place in Windows with from_file.` La tâche 18 y ajoute le lien. `limit` vaut 100 par défaut et 2 000 au plus ; `List` gagne `Notes []string`.

- [ ] **Écrire** `TestListFilesNotes` : une liste avec un PDF porte `Link to a PDF in a new tab: browsers do not show one inside a Window.` ; avec un HEIC, `Most browsers do not show a HEIC photo: ask for a JPEG.` ; avec une vidéo HEVC, `Many browsers do not play an HEVC video.` ; avec un fichier `located`, `A file marked located may still say where it was taken: tell the user before others see it.` ; sans eux, aucune note.
- [ ] **Écrire** `TestListFilesReach` : une IA limitée à une Room ne liste qu'elle ; une IA en lecture seule liste.
- [ ] Les lancer, échec ; implémenter. Les instructions MCP disent, dans les 2 048 premiers caractères : `The files of the user, such as photos, are in their Rooms: list_files names them, and from_file places them.`
- [ ] `TestToolListWithAFullCatalog` passe, son poids va dans la PR. **Commiter** : *Offer the files of Rooms to AIs.*

### Tâche 16 : après un remplacement

**Fichiers.** Modifier `internal/library/upload.go` (`Added.Outdated`), `internal/window/library.go`, `pages/files.tsx`.

**Interfaces.** `window` donne à `library` une seconde fonction, comme `SetShown` : `func (s *Service) SetOutdated(func(ctx context.Context, c *operation.Call, file int64) ([]string, error))`.

- [ ] **Écrire** `TestReplaceNamesTheWindowsToUpdate` : `outdated` nomme, à la personne de l'envoi, les Windows, hors corbeille, dont la version courante montre l'ancien contenu et que la personne peut changer ; pas une Window retirée par la modération, ni le brouillon d'un autre.
- [ ] La console demande : `2 Windows show the former equipe.jpg. Update them?` Elle appelle `update_window` pour chacune, avec chaque chemin et son `from_file`. Un refus reste à l'écran, à côté de sa Window, sans arrêter les autres.
- [ ] Vérifier dans Chrome : remplacer, mettre à jour, ouvrir la Window, puis revenir en arrière.
- [ ] **Commiter** : *Offer to update the Windows that show a replaced file.*

---

## PR 6 · Le lien d'envoi

### Tâche 17 : le jeton

**Fichiers.** Créer `internal/library/link.go`, `link_test.go`. Modifier `internal/account/tokens.go`, `internal/oauth/token.go`.

**Interfaces.**

```go
type Link struct {
	User    int64
	Kind    byte  // 'c', a connection over OAuth, or 't', a personal token
	AI      int64 // its id
	Room    int64
	Number  uint64 // random, kept with each file received
	Expires int64  // Unix time
}
func (l Link) Sign(key []byte) string
func VerifyLink(key []byte, s string, now time.Time) (Link, bool)
func (s *Service) holds(ctx context.Context, c *operation.Call, l Link) (client string, err error)

// The AI of a token or a connection, when it may add files to the Room; ErrInvalidToken otherwise.
func account.MayWrite(ctx context.Context, q account.RowQuerier, token int64) (client string, err error)
func oauth.MayWrite(ctx context.Context, q account.RowQuerier, connection, room int64) (client string, err error)
```

- [ ] **Écrire** `TestLinkIsSigned` : un octet changé, un autre secret, une heure passée, ou une capacité de `/-/frame/` échouent.
- [ ] **Écrire** `TestLinkFollowsItsAI`, un cas par raison de refus : personne désactivée, sortie de la Room ; connexion finie, passée en lecture seule, ou qui n'atteint plus la Room ; jeton personnel révoqué.
- [ ] Les lancer, échec ; implémenter avec HMAC-SHA256, comme `Frame`, sous une clé dérivée de celle de la bibliothèque et du mot `upload link`. **Commiter** : *Sign the upload links of AIs.*

### Tâche 18 : envoyer par le lien

**Fichiers.** Modifier `internal/library/{files,upload,link}.go`, `internal/web/upload.go` et leurs tests.

**Interfaces.** Deux opérations `PeopleOnly` et `Visitors`, avec `Secret: "the upload link"`, la première `ReadOnly` : `describe_upload_link` `{link}` → `{client, room, title, ends_at, files_left, bytes_left}` ; `start_link_upload` `{link, name, size, originals}` → `Started`. `list_files` prend `upload_link` et rend `upload: {page, send_to, ends_at}`. Route `PUT /-/upload/{link}/{name}` : le fichier entier, pour `curl -T`.

- [ ] **Écrire les tests** :
  - `TestSendWithCurl` : 201 et `equipe-2.jpg received, 1.2 MB. Place it with from_file "marketing/equipe-2.jpg".` ; 411 sans longueur ; un envoi coupé n'occupe plus rien ; un fichier `located` reçoit en plus `It may still say where it was taken.` ;
  - `TestLinkEndsWithItsAI` : la personne sort de la Room après `start_link_upload` ; `finish_upload` refuse, rien n'entre dans la bibliothèque ;
  - `TestLinkHasBounds` : le 201ᵉ fichier et l'octet au-delà de 2 Go sont refusés, envois en cours compris ;
  - `TestReadOnlyAIGetsNoLink` : la liste, et la note `This AI may only read, so it gets no upload link: the user can send files from the Files screen of the console.` ;
  - `TestTwoHundredFilesFromOneAddress` : 200 envois d'affilée passent, sans toucher à la limite des connexions ;
  - `TestLinkIsNotLogged` : le Logbook a le fichier, sa taille, la personne et `Claude (upload link)`, ni le jeton ni l'adresse IP ;
  - `TestSuspendedCahutTakesNoFile`.
- [ ] Les lancer, échec ; implémenter. `finish_upload` revérifie la personne et l'IA avec `holds`. La description de `list_files` gagne : `To get files from the person, ask for upload_link and give them its page: never write an image in base64.`
- [ ] Dans `internal/window/files.go`, le refus d'un base64 illisible ajoute : `never write an image in base64: list_files with upload_link gives a link to send it`. Un cas de `TestOneSourceForAFile` le vérifie.
- [ ] Mesurer la liste des outils. **Commiter** : *Take files at the upload link of an AI.*

### Tâche 19 : la page du lien

**Fichiers.** Créer `pages/upload.tsx`. Modifier `app.tsx` (`case "/upload"`, à côté de `/invitation`).

- [ ] La page lit le jeton après le `#` avec `fragment.ts`, nomme l'IA, la Cahut et la Room, et montre `DropZone` sans compte. Textes :
  - tête : `Send files to Marketing` et `Claude asked for them, at my.cahut.cloud. This page closes at 15:42.`
  - fin : `20 files received. Go back to your conversation and say it is done.`
  - lien fini : `This link has ended. Ask your AI for a new one.`
- [ ] Vérifier dans Chrome à 375 pixels, puis sur un vrai téléphone, iPhone et Android si possible : la photothèque s'ouvre, 20 photos partent, une photo HEIC d'iPhone arrive en JPEG.
- [ ] `make build` passe. **Commiter** : *Open upload links in the console.*

---

## PR 7 · Les aperçus pour l'IA

### Tâche 20 : `show`

**Fichiers.** Modifier `internal/operation/operation.go`, `internal/web/mcp.go`, `internal/library/files.go`, `pages/files.tsx`, et leurs tests.

**Interfaces.**

```go
// Picture is an image that an answer shows beside its JSON.
type Picture struct{ Name, Type string; Data []byte }
// Pictured is an output with pictures: MCP gives them to the AI, the API of the console does not.
type Pictured interface{ Pictures() []Picture }
```

`list_files` prend `show []string`, décrit `up to 10 photos or videos to see in small, as room/name` : la réponse ne liste alors que ces fichiers. `callTool` ajoute, pour chaque image, un `TextContent` avec son nom puis un `mcp.ImageContent`.

- [ ] **Écrire les tests** : `TestShowPhotos`, par MCP, deux photos donnent deux images JPEG de 640 pixels au plus, chacune après son nom, et jamais l'original ; sans `show`, aucune image ; onze noms sont refusés ; un PDF donne la note `tarifs.pdf has no preview.` ; un fichier hors de la portée de l'IA enveloppe `ErrNotFound` ; le Logbook dit `shows equipe.jpg, tour.jpg`.
- [ ] Les lancer, échec ; implémenter.
- [ ] La phrase sous la zone de dépôt devient : `Your AIs see the names of these files, and small previews of the photos they ask for, which go to the company that runs them.` La page du lien dit : `Claude may ask for small previews of these photos, which go to the company that runs it.`
- [ ] Mesurer la liste des outils : l'essai donne 47 340 octets. **Commiter** : *Show small previews of photos to AIs.*

---

## PR 8 · La doc, la release et la recette

### Tâche 21 : la doc et le skill du plugin

**Fichiers.** Créer `concepts/files.md` dans les docs, et l'ajouter au menu d'`astro.config.mjs`. Modifier `start/can-and-cannot.md`, `start/my-cahut.md`, `start/status.md`, `connect/publish.md`, `concepts/rooms-and-windows.md`, `concepts/access.md`, le [README](../README.md) (sa table des fonctions), `SKILL.md` et `plugin.json` (0.13.0), la feuille de route de cahut.cloud (`Home.astro`, `en.ts`, `fr.ts`), [CLAUDE.md](../CLAUDE.md) (le lot 13, `internal/library/`, `internal/disk/`).

- [ ] La page dit : envoyer depuis la console et par le lien, ce qui est réduit et effacé, ce qui part chez le fournisseur de l'IA, ce qu'un lecteur ouvre, les limites, les PDF, les HEIC et les HEVC, et ce que garde une Window dont on supprime le fichier.
- [ ] Le skill dit : demander le lien plutôt qu'écrire du base64, `curl -T` avec un terminal, regarder les photos avant d'écrire leurs légendes, ouvrir un PDF dans un nouvel onglet.
- [ ] Ouvrir une Window avec un PDF intégré et un PDF en lien dans Safari et dans Firefox. Le résultat va dans la page et dans la note de `list_files`.
- [ ] `make docs-reference`, `make sites` et `go test ./plugins/...` passent. **Commiter** : *Document the library of files.*

### Tâche 22 : la release

- [ ] `make check`, `make sites` et `make install-test`, sous Ubuntu puis AlmaLinux, sont verts sur `main`.
- [ ] Pousser le tag `v1.6.0`. Vérifier le brouillon (signature, sommes, binaires), puis l'installer en préproduction ; `cahut doctor` est vert.

### Tâche 23 : la recette

- [ ] Les cinq critères de la fin de lot, sur la préproduction.
- [ ] Avec claude.ai, Claude Code, ChatGPT, Mistral Vibe et Codex : l'IA demande-t-elle le lien d'elle-même ? Voit-elle vraiment les aperçus ? La légende d'une photo sans rapport avec son nom le dit. Un client qui ne passe pas les images à son modèle est nommé dans la doc.
- [ ] Une sauvegarde faite comme la doc le dit, puis restaurée, rend la bibliothèque et les Windows.
- [ ] Les résultats vont dans une section « Recette » de `docs/plan-lot-13.md`, avec le poids de la liste. La release est alors publiée, et la production passe en 1.6.0. La version des docs suit.

---

## Recette

Le 22 décembre 2026, sur `demo.staging.cahut.cloud`, une Cahut collaborative de la préproduction en 1.6.0, le binaire de la release.

**La mise en place.**
- Dix photos d'essai portent des noms neutres, `IMG_5001.jpg` à `IMG_5010.jpg` : une légende juste vient de l'image, pas du nom.
- Vingt photos de 4 032 pixels de large, 60 Mo en tout, et une vidéo de 314 Mo partent de la page du lien, dans un Chrome sans fenêtre à la taille d'un téléphone. La coupure du réseau est simulée par le navigateur.
- Codex (0.159.0) tourne en ligne de commande, dans un dossier vierge. On lui demande une galerie des photos, on envoie dix photos à l'adresse qu'il donne, puis on lui dit « C'est fait ».

**Les critères.**

| Critère | Résultat |
| --- | --- |
| 1. « Fais un site avec mes photos » | Passe avec Codex, en local et en préproduction. Il donne le lien de lui-même, demande les dix aperçus et publie en une trentaine de secondes. Les dix légendes de l'essai local sont justes. Non essayé dans claude.ai ni ChatGPT |
| 1. Vingt photos en moins d'une minute | Passe : 3,9 secondes. Non essayé sur un vrai téléphone |
| 2. Une vidéo de 300 Mo, coupée une minute | Passe, depuis la page du lien : coupée à 32 %, elle reprend où elle en était. Un second essai, coupé dix secondes, le mesure : 27 morceaux partent après la coupure, sur 38 |
| 3. Des images envoyées avec `curl` | Passe : dix photos en 1,2 seconde, sans base64 ni secret dans le Logbook. Envoyées par un script, pas par Claude Code |
| 4. Une photo de plus dans un site | Passe : l'appel pèse 215 octets, et ne porte que la page changée et un `from_file` |
| 5. Un lecteur sans compte | Passe : aucune adresse n'ouvre un fichier de la bibliothèque, et le lien d'envoi ne lit rien |

**La vidéo reçue est celle qui est partie.** Comparée par blocs de 64 Ko, elle n'en a qu'un de différent, sur 4 799 : la boîte `udta`, où un téléphone écrit le lieu, que Cahut blanchit comme prévu.

**La sauvegarde.** Faite et restaurée comme la doc le dit, elle rend les 192 fichiers des bibliothèques et des Windows avec la même empreinte. Les 20 liens durs sont gardés, et l'aperçu et la Window répondent.

**Le poids de la liste.** 44 outils et 42 091 octets pour une administratrice, sous la borne de 49 152 octets. Le catalogue des skills y est compris.

**L'installation.** L'essai sur AlmaLinux 10, avec une mise à jour, une mise à jour cassée et un retour en arrière, passe avec le code de la release. Celui sur Ubuntu passe dans la CI.

**Ce qui n'a pas été essayé.**
- Un iPhone et un téléphone Android réels, Safari et Firefox.
- claude.ai et ChatGPT : leurs connexions à la préproduction ont pris fin après la recette du lot 12.
- Claude Code, dont la connexion avait expiré sur la machine d'essai, et Mistral Vibe, dont le compte n'a plus de budget. On ne sait donc pas encore si ces quatre clients montrent les aperçus à leur modèle.
- Un disque qui se remplit au milieu d'un fichier.

---

## Hors du lot 13

Les fichiers des visiteurs d'une Window, une galerie qui se remplit seule, déposer sur la Window elle-même, convertir les vidéos, les dossiers, la lecture d'un fichier par l'IA, `from_file` dans un skill, et les entrées de fichiers de MCP quand des clients les prendront.
