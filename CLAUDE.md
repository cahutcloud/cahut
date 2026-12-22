# CLAUDE.md

Guidance for Claude Code in this repository.

## The project

Cahut is a self-hosted, open source home for what AIs make: documents, decks, dashboards and small apps, published over MCP to the user's own server and shared by link. It is a personal project by Olivier Durand, independent of any company and of any AI vendor.

The V0 was built batch by batch, following the V0 plan, and passed its acceptance on a blank Ubuntu server on 27 October 2026, with Claude and ChatGPT; AlmaLinux is covered by the install test under Lima only ([docs/recette-v0.md](docs/recette-v0.md)). Batch 1 is the first vertical slice: an AI publishes a Window over MCP with a personal token, Cahut serves it over HTTPS at `<domain>/<room>/<window>/` in a CSP sandbox, and the call goes to the Logbook. A server already holds several Cahuts, each declared by its domain. Batch 2 ([docs/plan-lot-2.md](docs/plan-lot-2.md)) brought people who sign in, administrators of each Cahut and of the server, team Rooms with their rights, and the web console with its HTTP API, served under `/console/` on port 443 since [ADR 20](docs/adr/0020-console-under-a-path-of-port-443.md). Batch 3 ([docs/plan-lot-3.md](docs/plan-lot-3.md)) brought OAuth for AI clients: each Cahut is its own authorization server, on port 443 for the servers of AI clients, and a person grants an AI some Rooms and a scope on a consent screen in the console ([ADR 16](docs/adr/0016-oauth-for-ai-clients.md), [ADR 17](docs/adr/0017-oauth-endpoints-on-port-443.md)). Batch 4 ([docs/plan-lot-4.md](docs/plan-lot-4.md)) brought two versions per Window with a rollback, the trash, the access of each Window (Room only by default, internal, Key or public, until a date), readers who sign in on port 443 through the console, and the declaration of what a Window loads and calls, held by its CSP ([ADR 19](docs/adr/0019-window-versions-access-and-declaration.md)). Batch 5 ([docs/plan-lot-5.md](docs/plan-lot-5.md)) brought Knock first: an AI that calls an operation that cannot be undone, or that changes what a person may do, gets a Knock, which the person it acts for approves or declines in the console; Windows in the trash can be purged, team Rooms deleted, and the reach of a connected AI changed ([ADR 21](docs/adr/0021-ais-knock-first.md)). Batch 6 ([docs/plan-lot-6.md](docs/plan-lot-6.md)) brought a skill for Claude, packaged as a plugin in a marketplace of this repository and served by each Cahut as a zip ([ADR 22](docs/adr/0022-house-style-of-each-cahut.md)). Cahut has no house style: each Window carries its own look, and the skills of a Cahut bring the brand of an organization ([ADR 49](docs/adr/0049-no-house-style.md), [ADR 64](docs/adr/0064-the-skills-of-a-cahut.md)). Batch 7 ([docs/plan-lot-7.md](docs/plan-lot-7.md)) brought the installation, the first start and the updates: signed releases that each server installs with a health check and a rollback ([ADR 24](docs/adr/0024-signed-releases-and-updates.md)), a first start guided in the browser from a single-use link ([ADR 25](docs/adr/0025-first-start-in-the-browser.md)), and a Cahut at the public IPv4 address of its server until it has a domain ([ADR 26](docs/adr/0026-cahut-at-an-ip-address.md), [ADR 28](docs/adr/0028-ip-address-of-a-cahut-is-ipv4.md)); `cahut doctor` diagnoses a server, and an install test runs in CI and in virtual machines. Batch 8 ([docs/plan-lot-8.md](docs/plan-lot-8.md)) brought ChatGPT as the second AI client, through the same tools as Claude, each with a title and no output schema ([ADR 29](docs/adr/0029-chatgpt-second-ai-client.md)); a security review in five areas and its fixes ([docs/revue-securite-v0.md](docs/revue-securite-v0.md)); and the acceptance of the V0, replayed by a test in CI and written step by step for two blank servers ([docs/recette-v0.md](docs/recette-v0.md)). Batch 9 ([docs/plan-lot-9.md](docs/plan-lot-9.md)) brought e-mail: each Cahut sends through the SMTP relay that its administrators set, and without one sends nothing and shows no feature of e-mail ([ADR 31](docs/adr/0031-e-mail-through-a-relay.md), [ADR 34](docs/adr/0034-e-mail-through-the-relay-of-each-cahut-only.md)); people have an address where their links and notices go, a forgotten password sends a link, and the members of a Room invite people to read a Window, with a personal link for a Window with a Key. Batch 10 ([docs/plan-lot-10.md](docs/plan-lot-10.md)) brought the data of Windows: each Window keeps what its readers write in a SQLite database of its own, which its pages read and write at `.data/` as its declaration says, and which the members of its Room and their AIs read and change after a copy; the SQL of Windows runs in workers that the binary starts again, confined by Landlock on Linux ([ADR 56](docs/adr/0056-a-database-for-each-window.md), [ADR 57](docs/adr/0057-the-list-of-tools-under-40-kb.md)). Batch 11 ([docs/plan-lot-11.md](docs/plan-lot-11.md)) brought the console of the server: its administrators look after every Cahut from `/server/` of any domain, and call in a Cahut what serves the server only, while the console of each Cahut keeps to its people ([ADR 58](docs/adr/0058-a-console-for-the-server.md)). Batch 12 ([docs/plan-lot-12.md](docs/plan-lot-12.md)) brought the skills of a Cahut: its administrators and each person write or import skills in the format of Agent Skills in the console, every AI connected to the Cahut finds those of the Cahut in the description of `find_skills`, lists them all with `find_skills` and reads them with `get_skill`, an AI publishes a Window only once it has read the skills marked for every Window, and a Window copies the files of a skill with `from_skill`; the list of tools stays under 48 KB ([ADR 64](docs/adr/0064-the-skills-of-a-cahut.md), [ADR 65](docs/adr/0065-the-list-of-tools-under-48-kb.md)). Batch 13 ([docs/plan-lot-13.md](docs/plan-lot-13.md)) brought the library of files: an update of a Window gives only what changes; each Room keeps the photos, videos, PDFs and other files that its people send in parts from the **Files** screen of the console, or at the upload link that an AI gives with `list_files`, whose page opens without an account and whose address takes `curl -T`; the browser makes photos smaller, and the server erases where photos and videos were taken; an AI sees small previews on demand and places a file with `from_file`, a hard link to the one content that the disk keeps ([ADR 66](docs/adr/0066-an-update-gives-what-changes.md), [ADR 67](docs/adr/0067-a-library-of-files-in-each-room.md)).

The website (`cahut.cloud`) and the documentation (`docs.cahut.cloud`) are Astro sites in [sites/](sites/README.md), built on the brand guidelines ([ADR 12](docs/adr/0012-website-and-docs-as-astro-sites.md)). The website's `/brand` page gives access to the brand, and its `/project` section is built from the community files at the root of the repository ([ADR 18](docs/adr/0018-project-pages-from-community-files.md)).

Read before working on anything substantial:

- [README.md](README.md): the public pitch, scope, governance model and technical choices.
- [docs/brief-projet.md](docs/brief-projet.md): the full project brief, in French, with the open questions.
- [docs/plan-v0.md](docs/plan-v0.md): the development plan for the V0 (the MVP), in French: scope, batches, milestones and decisions to make.
- [docs/plan-lot-2.md](docs/plan-lot-2.md): the detailed plan of batch 2 (people, team Rooms and the console), in French: operations, screens and pull requests.
- [docs/plan-lot-3.md](docs/plan-lot-3.md): the detailed plan of batch 3 (OAuth for AI clients), in French.
- [docs/plan-lot-4.md](docs/plan-lot-4.md): the detailed plan of batch 4 (versions, access and declaration of Windows), in French.
- [docs/plan-lot-5.md](docs/plan-lot-5.md): the detailed plan of batch 5 (Knock first), in French.
- [docs/plan-lot-6.md](docs/plan-lot-6.md): the detailed plan of batch 6 (skill for Claude), in French.
- [docs/plan-lot-7.md](docs/plan-lot-7.md): the detailed plan of batch 7 (installation, first start and updates), in French.
- [docs/plan-lot-8.md](docs/plan-lot-8.md): the detailed plan of batch 8 (second AI client and acceptance of the V0), in French.
- [docs/plan-lot-9.md](docs/plan-lot-9.md): the detailed plan of batch 9 (e-mail from each Cahut), in French.
- [docs/plan-lot-11.md](docs/plan-lot-11.md): the detailed plan of batch 11 (the console of the server), in French.
- [docs/plan-lot-10.md](docs/plan-lot-10.md): the detailed plan of batch 10 (the data of Windows), in French.
- [docs/plan-lot-12.md](docs/plan-lot-12.md): the detailed plan of batch 12 (the skills of a Cahut), in French.
- [docs/plan-lot-13.md](docs/plan-lot-13.md): the detailed plan of batch 13 (the library of files), in French.
- [docs/revue-securite-v0.md](docs/revue-securite-v0.md): the security review of the V0, in French: its method, what was found sound, each finding and what was done about it.
- [docs/recette-v0.md](docs/recette-v0.md): the acceptance of the V0, in French: the five criteria, what CI checks, the steps on two blank servers, and the results of each run.
- [docs/gouvernance.md](docs/gouvernance.md): how the project is governed and how it lives, in French: roles, contributions, channels, releases, security, name, license and money, and the decisions still open.
- [docs/adr/README.md](docs/adr/README.md): the architecture decision records, in English. They settle the web server and TLS, the database, the console, OAuth, the module path and releases, then several Cahuts per server, the addresses of Rooms and Windows, the Window sandbox, the console's port, the website and documentation, and then people, sessions and rights, the console's HTTP API, the license, OAuth for AI clients, the port of its endpoints, the project pages of the website, the versions, access and declaration of Windows, the console under a path of port 443, Knock first, the skill for Claude, signed releases and updates, the first start in the browser, a Cahut at an IP address, the previews of Windows in the console, the IPv4 address of a Cahut without a domain, ChatGPT as the second AI client, the kind and limits of each Cahut, the e-mail that each Cahut sends through its own relay only, and the page of each Room, with its previews, the Window that its owners choose for it, and the brand of Cahut, the console in English and French, the codes of the refusals that people meet, which the console says in its language, the root of each Cahut, which opens its console, the name and handle that each person changes, which their personal Room follows, the icon that each Cahut gives to browsers, favicon services and AI clients, the PROXY protocol that Cahut reads from the proxies it trusts, to see the address of each client behind them, the legal pages that each Cahut links from the pages it serves itself, which the administrators of its server give, and the console, which holds the session of a person and that of an administrator of the server together, and shows them in two bars, each of which signs out of its own session, the `blob:` and `data:` URLs that the pages of a Window make and fetch, the note of an invitation, which carries bold, italics and lists, the deletion of a person by the administrators of a Cahut, with the Rooms that are theirs alone, the suspension of a Cahut by the administrators of its server, which keeps everything and serves nothing until they resume it, a Cahut without a house style, until a module of skills brings the brand of an organization, the id of each Window, which never changes and gives it a permanent address, with its name, its title and its description, which its people change, the sharing of a Window by its permanent address, which shows the robots of previews a card of Cahut, the share links, which open a Window to whoever holds them, without an account or a Key, until they end, the Windows that open to their author alone, which a share link that opens once gives a single reader, the console of the server, under `/server/` of every domain, where its administrators look after every Cahut, apart from the console of each Cahut, which keeps to its people, the deletion of their own account by each person, unless the administrators of their Cahut turn it off, the sign-in of people with their handle or their e-mail address, where a new password ends the wait of refused sign-ins, the first steps of the console, which guide each person to a first AI, a first Window and a first share, and lead to the listing of a Cahut in the directory of Claude, the skills of a Cahut, which its administrators and each person write in the console, and which every AI connected to it finds in its list of tools and reads, those marked for every Window before it publishes one, the list of tools, which stays under 48 KB, the update of a Window, which gives only what changes, and the library of files of each Room, which people fill from the console or from a link of their AI, and which AIs place in Windows.
- [docs/charte-graphique/README.md](docs/charte-graphique/README.md): the brand guidelines, in French.

The implementation language is **Go** (decided, see the README). The brief still lists Go or Rust as open: the README and the ADRs are the current reference.

## Languages

- Talk with Olivier in French.
- Write in English everything that will be public at launch: README, code, comments, commit messages, pull requests, product copy, interface text, the website and the documentation.
- The website has a French version too, under `/fr/`: its words live in `sites/cahut.cloud/src/i18n/fr.ts`, next to the English ones in `en.ts`. Change both together.
- The console speaks English and French too ([ADR 36](docs/adr/0036-console-in-english-and-french.md)): each screen keeps its words in both languages next to its code, in `const t = words({ en: { … }, fr: { … } })` from [i18n.ts](internal/console/ui/src/i18n.ts). Change both together; the build fails when a French word is missing. The words of the house stay in English, and so does what the server writes, but for the refusals that carry a code ([ADR 37](docs/adr/0037-refusals-with-a-code-for-the-console.md)), which [refusals.ts](internal/console/ui/src/refusals.ts) says in both languages.
- `docs/` stays in French for now (brief, V0 plan and brand guidelines), except `docs/adr/`, in English because the records are public at launch. Use correct French spelling with all accents.

## Build and test

The Go version is set by the `toolchain` line of `go.mod`; the `go` command downloads that toolchain when the local one is older. Run `make` to list the tasks:

| Task | What it does |
| --- | --- |
| `make build` | Builds the console, then `bin/cahut` for this machine with the console embedded |
| `make dev` | Serves the Cahuts of `tmp/dev` on http://localhost:8080, and their console at http://localhost:8080/console/ |
| `make console` | Builds the console into `internal/console/ui/dist` |
| `make console-dev` | Serves the console with live reload on http://localhost:5173/console/, against the API of `make dev` |
| `make test` | Runs the tests with the race detector |
| `make lint` | Checks that `go.mod` is tidy, then runs golangci-lint |
| `make vuln` | Runs govulncheck: known vulnerabilities that the code reaches, in Go and the modules |
| `make fmt` | Formats the code (gofmt, goimports) |
| `make check` | Lint, govulncheck and tests, as CI runs them: run it before pushing |
| `make snapshot` | Builds the release archives into `dist/`, without publishing |
| `make release-check` | Validates `.goreleaser.yaml` |
| `make install-test` | Runs `install.sh`, an update and a rollback in a blank virtual machine with Lima (`SYSTEM=almalinux-10` or `ubuntu-24.04`) |
| `make site-dev` | Serves cahut.cloud on http://localhost:4321 |
| `make docs-dev` | Serves docs.cahut.cloud on http://localhost:4322 |
| `make docs-reference` | Writes the reference of the docs from the code: run it after changing an operation or a command |
| `make console-types` | Writes the TypeScript types of the console's API from the code: run it after changing an operation |
| `make sites` | Builds both sites, as CI does: run it after changing `sites/` or the brand |

golangci-lint, GoReleaser and govulncheck run through `go run`, at the versions pinned in the Makefile: nothing needs installing. The sites and the console need Node.js at the version of [.nvmrc](.nvmrc) (`nvm use`); their tasks install the npm packages on first run. `make build`, `make dev` and `make snapshot` build the console, so they need Node.js; `make test`, `make lint` and `make check` do not. The binary embeds the console only with the `console` build tag: a plain `go build` serves a notice in its place ([internal/console](internal/console/console.go)).

To try a Cahut on this machine, run `make dev`, then, in another terminal:

```bash
go run ./cmd/cahut domain add --data tmp/dev localhost
go run ./cmd/cahut user create --data tmp/dev --handle you --name "Your Name" --admin
claude mcp add --transport http cahut-dev http://localhost:8080/mcp
claude mcp login cahut-dev
```

Open the link that `user create` prints to choose a password. Without a relay, `make dev` writes the e-mail of its Cahuts to `tmp/dev/mail/` as `.eml` files, and logs their links. `claude mcp login` then sends you to the consent screen of the console, over OAuth; `--no-browser` prints its address instead. A personal token works too: `go run ./cmd/cahut token create --data tmp/dev --user you --name "Claude Code"`, then `claude mcp add` with `--header "Authorization: Bearer <token>"`. When port 8080 is taken, `go run -tags console ./cmd/cahut serve --dev --data tmp/dev --dev-addr localhost:8090` serves elsewhere, OAuth included; the links that the commands print still name port 8080.

Windows open at `http://localhost:8080/<room>/<window>/`, to the members of their Room by default: a reader signs in through the console's `/console/read` page, and the page of each Window in the console sets its access and its Key. An AI that asks for something that knocks first gets the link of its Knock, `http://localhost:8080/console/knocks/<id>`, where its person approves it. The link that `user create` prints opens the console at `http://localhost:8080/console/activate#…`, and its API answers at `http://localhost:8080/console/api/<operation>` ([ADR 14](docs/adr/0014-console-http-api.md)). The console of the server answers at `http://localhost:8080/server/` of any declared domain, and its API at `/server/api/<operation>` and `/server/api/cahuts/<domain>/<operation>` ([ADR 58](docs/adr/0058-a-console-for-the-server.md)). To try a second Cahut, declare `beta.localhost` too: Chrome, Firefox and curl resolve `*.localhost` to this machine. Once the server holds several Cahuts, the commands that act in one take `--domain`. `go run ./cmd/cahut logbook --data tmp/dev` prints the Logbook of a Cahut.

On a server, [install.sh](install.sh) installs a release, or a binary given with `--binary`, as the `cahut` systemd service, and declares the Cahut of `--domain`; run it with `--help`. Administration commands run as the service user, with the binary's full path, since sudo on AlmaLinux does not search `/usr/local/bin`: `sudo -u cahut /usr/local/bin/cahut token create ...`. `sudo /usr/local/bin/cahut update` installs a new release as root, with a snapshot of the databases, a health check on `http://127.0.0.1/-/healthz` and a rollback; `--binary` does the same with a local build, and the `cahut-update` timer of systemd runs it every day as `CAHUT_UPDATES` says ([ADR 24](docs/adr/0024-signed-releases-and-updates.md)). Never run a command that opens the databases as root: SQLite would leave root-owned files that the service cannot open.

CI ([.github/workflows/ci.yml](.github/workflows/ci.yml)) runs on every pull request and on `main`: lint, a check that the reference of the docs is up to date, tests, an install test on the blank Ubuntu machine of GitHub ([test/install/run.sh](test/install/run.sh): install.sh, cahut doctor, an update and a rollback), and a GoReleaser snapshot build that checks the linux/amd64 and linux/arm64 binaries are static. [sites.yml](.github/workflows/sites.yml) builds the sites on pull requests that touch them, the brand or `install.sh`, and on `main` uploads them to the web server with rsync over SSH, once the repository's variables name it ([sites/README.md](sites/README.md#deployment)). Pushing a `v*` tag runs [release.yml](.github/workflows/release.yml), which drafts a GitHub release with the archives, their checksums and the Ed25519 signature of the checksums, made with the `CAHUT_RELEASE_KEY` secret ([ADR 24](docs/adr/0024-signed-releases-and-updates.md)); a person reviews and publishes it. The public keys live in `internal/release/release-keys.pem` and in `install.sh`, which a test keeps the same.

## Code conventions

- Module path `cahut.cloud`. The entry point is `cmd/cahut`; everything else lives under `internal/`.
- Binaries are static, built with `CGO_ENABLED=0`. Never add a dependency that needs cgo.
- Prefer the standard library. A new dependency needs a reason, stated in the pull request.
- Every action goes through the operation registry ([ADR 1](docs/adr/0001-operation-registry.md)). MCP tools, the HTTP API, the command line and SSH are thin adapters: decode, call the registry, encode. No business logic and no storage access in them. An operation is an `operation.Op` registered in `cahut.Open`, or in `server.Open` for the operations of the server as a whole. It states its `Level` (any person, Cahut administrators, server administrators), whether it is `PeopleOnly` (it proves who someone is, such as `sign_in`, or serves the console, such as `preview_windows`) and whether it is `KnockFirst` ([ADR 13](docs/adr/0013-people-sessions-and-rights.md)), or knocks for some calls only (`KnocksWhen`, with `Call.Knock` in its `Run`). Every operation of a Cahut that is not `PeopleOnly` becomes an MCP tool, offered to the AIs whose person has its level, with its JSON Schemas generated from the Go input and output types. The registry reads the person's role and state in the transaction of each call: rights on a Room are checked by the operations.
- A Cahut never reads the records of another. Each has its own database, opened from the domain of the request before anything else.
- The SQL of the data of Windows runs only in the workers of `windata.Pool`, never in the process of the service, and only under the policy of its kind (`internal/windata/policy.go`): a new SQLite function is allowed or denied by name, and a test fails until it is ([ADR 56](docs/adr/0056-a-database-for-each-window.md)).
- Every operation states a `Title` in a few words of plain English, which MCP clients show to the person; a test checks them all.
- Each Cahut has a single write connection to its database. Slow work of a call, such as checking a password or fetching a document from the internet, goes in the operation's `Prepare`, which runs before the transaction, reads with `Call.Read` and keeps what `Run` needs with `Call.Keep`.
- Errors meant for the caller wrap `operation.ErrInvalid`, `ErrNotFound` or `ErrForbidden`, with a message that tells an AI how to fix its call. Any other error is internal: adapters hide it and the Logbook keeps it.
- A refusal that people meet in the console is declared once, in a variable, with `operation.NewRefusal`, or `operation.NewRefusalOf` when its message holds values (an `operation.Quoted` value is quoted as `%q` quotes it), and a code in snake_case: the API gives the code and the values next to the English message, and the console says it in its language. Run `make console-types`, then give the code its sentence in both languages in [refusals.ts](internal/console/ui/src/refusals.ts). A code is a contract: never rename it, nor give it to another refusal ([ADR 37](docs/adr/0037-refusals-with-a-code-for-the-console.md)).
- Never put a token, a password or file contents in a Logbook entry (`Call.Log`). The Logbook cuts each field to a few hundred bytes.
- An operation offered to AIs that changes something either knocks first or names the operation that undoes it, in `undo` of [internal/web/acceptance_test.go](internal/web/acceptance_test.go): the test of governance fails otherwise.
- A call of an AI that knocks first runs to its end to be checked, then is rolled back, and makes a Knock that its person approves in the console ([ADR 21](docs/adr/0021-ais-knock-first.md)). An operation that knocks keeps its effects in its transaction and touches the disk only after the commit (`Call.AfterCommit`), takes no secret in its input, and gives its output to a person only (`Call.Approved`).
- Schema changes are new numbered files in `internal/store/migrations/cahut/` or `internal/store/migrations/server/`. Never edit a migration that has been released. A migration that makes again a table that others refer to starts with the line `-- foreign keys off`, as SQLite asks ([store.go](internal/store/store.go)).
- A new architecture decision is a new record in `docs/adr/`. Never rewrite an accepted record: supersede it.
- The bytes of a library go through `library.Service` alone: they are cleaned before they enter it, kept once in `library/`, linked into the versions of Windows, and never written to again. A file that a person sends goes outside MCP and outside the registry, in parts; what adds it to a library is an operation ([ADR 67](docs/adr/0067-a-library-of-files-in-each-room.md)).
- Cahut serves nothing under `/-/` for Windows to link: a Window carries its CSS, fonts and scripts among its own files ([ADR 49](docs/adr/0049-no-house-style.md)).
- Never name a file `claude.md`, in any case: macOS ignores case, and Claude Code reads such a file as instructions, like `CLAUDE.md`.
- The sites and the console follow the same rule for npm packages: a reason in the pull request, an exact version, and no install scripts ([sites/.npmrc](sites/.npmrc), [internal/console/ui/.npmrc](internal/console/ui/.npmrc)). Add them with `npm install <package> --workspace <site>` in `sites/`, or with `npm install <package>` in `internal/console/ui/`, never in another folder.
- Versions to keep in step: golangci-lint and GoReleaser are pinned both in the Makefile and in the workflows. Actions are pinned by commit hash, with the version in a comment; Dependabot updates them, and the npm packages of the sites too. Raise the `toolchain` line of `go.mod` when Go ships a patch release. `.nvmrc` holds the Node.js LTS line for the whole repository.

## Product rules that shape the code

These are decided and should hold in every design and every line of code:

- **Bounded operations.** AIs act through typed operations (publish a page, create a database, share a link), over MCP or forced-command SSH. Never a free shell.
- **Knock first.** What can be undone, the AI does alone. What cannot (permanent deletion, making a Window public, adding a person, changing permissions, erasing backups) waits for a human to approve it in the console, with a notification and an expiry.
- **Everything is logged.** Every action records which AI, on whose behalf, what it did and with what result.
- **One API.** The web console uses the same API as the AIs. An operation kept for people is an exception that an ADR states, such as deleting a file of a library ([ADR 67](docs/adr/0067-a-library-of-files-in-each-room.md)).
- **No AI on the server.** The AIs stay outside and connect over MCP.
- **One server, one or more Cahuts**, on a standard AlmaLinux or Ubuntu. Each Cahut has its own domain, people and database, and shares nothing else with the others ([ADR 8](docs/adr/0008-several-cahuts-per-server.md)). Data stays on that server; backups go only to the external S3 or SFTP storage the admin chooses.
- **Isolation.** Every file of a Window is served in a CSP sandbox ([ADR 10](docs/adr/0010-windows-in-a-csp-sandbox.md)): its scripts cannot read other Windows, the console or the reader's session. Each app runs in an unprivileged container with resource limits.

## Vocabulary

Product text speaks the language of the house, in plain English. Use these words consistently in the interface, the docs and the site:

| Word | Meaning |
| --- | --- |
| Cahut | An instance on the user's server, at its own domain; one server can hold several |
| Room | A personal or team space, with its members, at `<domain>/<room>` |
| Window | A living page: document, deck, dashboard or app, at `<domain>/<room>/<window>` |
| Key | The password that opens a protected Window |
| Knock first | The rule that the AI asks before any irreversible action |
| Logbook | The record of every action |

Each Window opens to its Room only (the default), to everyone signed in to its Cahut (internal), to anyone with its Key, or to the public. The word Door is gone: speak of a Window's access.

Cahut, Room, Window and Key take a capital in running text ("3 Rooms in your Cahut", "This Key no longer opens Q3 review."). An instance is a Cahut, with a capital, like the product. Never write "CAHUT"; lowercase "cahut" exists only in the logo and in commands.

In French, the words of the house keep their English form and take a gender. A Cahut is feminine, as a « cahute » is: « une Cahut », « ma Cahut », « cette Cahut », « la Cahut de example.com », and its adjectives, participles and pronouns agree (« une Cahut individuelle », « elle »). A Room, a Window and a Key are feminine too; a Knock and the Logbook are masculine.

## Brand

For anything visual (site, console, mockup, slide, social image, e-mail, illustration) or any product copy, use the project skill **`charte-graphique-cahut`** in [.claude/skills/charte-graphique-cahut/](.claude/skills/charte-graphique-cahut/SKILL.md). The short version:

- Take colors, type, spacing, radii and shadows from [docs/charte-graphique/tokens/cahut-tokens.css](docs/charte-graphique/tokens/cahut-tokens.css). Never retype hex values.
- Use the logo SVG files as they are. Never redraw, recolor or rebuild the logotype.
- Interface components come from [docs/charte-graphique/ui/cahut-ui.css](docs/charte-graphique/ui/cahut-ui.css) (`c-` classes).
- Cahut's own brand applies to its own screens: the console, the pages of a Cahut that readers see (the page of a Room, of a Key, the sign-in), its e-mails and its sites. A Window carries the look that its AI gave it, never the brand of Cahut.
- The sites and the console import brand files through the `@charte` alias (`@charte/tokens/cahut-tokens.css`), which points to `docs/charte-graphique`. Never copy a token, a font or a logo into `sites/` or `internal/console/ui/`.

Changing the logo, the palette, the tokens or the vocabulary is a change to the brand guidelines: update the guidelines README, `index.html`, both token files (CSS and JSON, kept in sync by hand) when tokens change, the PNG renders, the PDF (`node .claude/skills/charte-graphique-cahut/scripts/imprimer-charte.mjs`), and bump the version in the changelog table.

## Repository layout

```
cmd/cahut/             Entry point of the cahut binary
internal/
  operation/           The registry of operations, the only way in (ADR 1)
  logbook/             The record of every action
  store/               SQLite database and its migrations
  credential/          Passwords (Argon2id), random tokens and codes, and their hashes
  account/             People, roles, activation links, sessions, sign-in and personal tokens
  room/                Rooms: personal and team Rooms, their owners and members, rights in a Room
  oauth/               The OAuth authorization server of each Cahut: clients, consent, tokens, connected AIs (ADR 16)
  knock/               Knocks: the calls of AIs that wait for their person, who approves or denies them (ADR 21)
  mail/                E-mail: the relay of each Cahut, its sealed password, the queue (ADR 31, ADR 34)
    mailtest/          An SMTP relay in memory, for tests
  notice/              The notices that time brings: the end of an access, limits, the disk of the server (ADR 31)
  window/              Windows: publish, describe, list, files on disk
  skill/               Skills: their format and zip, the operations, the catalogue in find_skills, the gate of Windows and from_skill (ADR 64)
  library/             The library of files of each Room: contents kept once, uploads in parts and by link, cleaning, thumbnails, signed addresses (ADR 67)
  windata/             The database of each Window: the workers that run its SQL, confined, and their pool (ADR 56)
  disk/                The free space of the server, which every write that adds to it checks first
  mediatype/           The media type of a file from its name, the same on every server for common text files
  card/                The card of a Window, which the previews of its links show, drawn in Go (ADR 51)
  cahut/               Assembles a Cahut: its database, registry and operations
  server/              The server as a whole: its Cahuts and their domains, its administrators
  web/                 HTTP(S): MCP endpoint, Windows by domain and path, the console's API, certificates
  cli/                 Command line: serve and the administration commands
  reference/           Writes the reference of the docs from the code (make docs-reference)
  apitypes/            Writes the TypeScript types of the console's API from the code (make console-types)
  console/             The web consoles, of each Cahut and of the server, embedded with the console build tag (ADR 5, ADR 58)
    ui/                Their Preact app, built by Vite with an entry for each; src/api.gen.ts comes from make console-types
  version/             Build information, printed by cahut version
  release/             The keys that sign releases, and the check of a release's signature and checksums (ADR 24)
  update/              The updater, run as root: releases, snapshot, health check and rollback, and the state the service reads
  releasesign/         Signs the checksum file of a release, run by GoReleaser
docs/
  adr/                 Architecture decision records (English)
  brief-projet.md      Project brief (French)
  plan-v0.md           V0 development plan (French)
  plan-lot-2.md        Detailed plan of batch 2 (French)
  plan-lot-3.md        Detailed plan of batch 3 (French)
  plan-lot-4.md        Detailed plan of batch 4 (French)
  plan-lot-5.md        Detailed plan of batch 5 (French)
  plan-lot-6.md        Detailed plan of batch 6 (French)
  plan-lot-7.md        Detailed plan of batch 7 (French)
  plan-lot-8.md        Detailed plan of batch 8 (French)
  plan-lot-9.md        Detailed plan of batch 9 (French)
  plan-lot-11.md       Detailed plan of batch 11 (French)
  plan-lot-10.md       Detailed plan of batch 10 (French)
  plan-lot-12.md       Detailed plan of batch 12 (French)
  plan-lot-13.md       Detailed plan of batch 13 (French)
  revue-securite-v0.md Security review of the V0 (French)
  recette-v0.md        Acceptance of the V0 (French)
  gouvernance.md       Governance and project life (French)
  charte-graphique/    Brand guidelines with all source files (French)
plugins/               Plugins for AI clients, under Apache-2.0; plugins.go embeds the skill that each Cahut serves (ADR 22)
  cahut/               The Cahut plugin for Claude: the skill, and the MCP server of a Cahut
.claude-plugin/        marketplace.json: this repository as a marketplace of Claude Code plugins
sites/                 npm workspace of the sites (ADR 12)
  cahut.cloud/         The website, Astro, with the brand at /brand
  docs.cahut.cloud/    The documentation, Astro with Starlight
  brand/               @cahut/brand: the brand of docs/charte-graphique for the sites
.github/
  assets/              The GIF at the head of the README
  workflows/           CI, sites and release
  ISSUE_TEMPLATE/      The bug report and accepted feature forms; config.yml sends questions to the Discussions
  PULL_REQUEST_TEMPLATE.md   What a pull request says
  CODEOWNERS           Who reviews each path: the lead maintainer, for now
  dco.yml              Settings of the DCO app, which checks the sign-offs
  rulesets/            The protection of main and of release tags, to apply with the API
  FUNDING.yml          The Sponsor button
  dependabot.yml       Weekly updates of Go modules, npm packages and actions
.claude/skills/
  charte-graphique-cahut/   Project skill for the brand
  tri-des-tickets/          Project skill for triaging the issues, as docs/gouvernance.md says
GOVERNANCE.md          How the project is run: the public summary of docs/gouvernance.md
CONTRIBUTING.md        What helps, how a change gets in, the DCO and the rule on AI-assisted work
CODE_OF_CONDUCT.md     The Contributor Covenant 3.0
SECURITY.md            How to report a vulnerability
SUPPORT.md             Where to ask for help
TRADEMARK.md           Using the name and the logo
LICENSE                The AGPL-3.0 (ADR 15)
install.sh             Installs Cahut on a server as a systemd service; cahut.cloud serves it at /install.sh
test/install/          The install test, run by CI on Ubuntu and by make install-test in virtual machines
Makefile               Development tasks
.nvmrc                 Node.js version, for the sites
.golangci.yml          Linter configuration
.goreleaser.yaml       Release build
```

## Writing style

The README sets the tone: short sentences, concrete verbs, no hype. No exclamation marks, no capitals for emphasis, no promises of AI magic: Cahut hosts the work, it does not create it.

## Git

- `main` is the default branch. Work on a topic branch (`claude/<topic>` for Claude sessions) and open a pull request. CI must be green before merging. Pull requests are merged by squash, the only method the repository allows.
- Sign off every commit with `git commit -s`, as [CONTRIBUTING.md](CONTRIBUTING.md#sign-your-commits) asks: the DCO app checks it on every pull request. Olivier asks Claude sessions to sign off in his name, with the git identity of this checkout; he answers for what he merges.
- Commit messages in English: a short imperative subject line, then a body that says what changed and why.
- Triage the issues with the project skill **`tri-des-tickets`** in [.claude/skills/tri-des-tickets/](.claude/skills/tri-des-tickets/SKILL.md), which applies [docs/gouvernance.md](docs/gouvernance.md). Nothing is commented, labeled or closed on GitHub before Olivier has read it.
- The repository is public since 24 October 2026, history included. Keep it free of references to other projects, employers or clients, and never commit secrets: secret scanning blocks the pushes that hold one.
