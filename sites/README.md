# Sites

The website and the documentation of Cahut, as decided in [ADR 12](../docs/adr/0012-website-and-docs-as-astro-sites.md).

| Folder | Address | What it is |
| --- | --- | --- |
| `cahut.cloud/` | https://cahut.cloud | The website, an [Astro](https://docs.astro.build) site, with the brand at `/brand` |
| `docs.cahut.cloud/` | https://docs.cahut.cloud | The documentation, an Astro site with [Starlight](https://starlight.astro.build) |
| `brand/` | | `@cahut/brand`, the Astro integration of the brand that both sites use |

The folders form one npm workspace, with one lockfile, `package-lock.json`.

## Working on the sites

The sites need Node.js at the version of [`.nvmrc`](../.nvmrc). With nvm, run `nvm use` in the repository. Then, from the repository's root:

| Task | What it does |
| --- | --- |
| `make site-dev` | Serves cahut.cloud on http://localhost:4321 |
| `make docs-dev` | Serves docs.cahut.cloud on http://localhost:4322 |
| `make sites` | Builds both sites into their `dist/` folders, as CI does |
| `make docs-reference` | Writes the reference of the docs from the code, with Go only |

The first task installs the packages with `npm ci`. To add a package, run `npm install <package> --workspace <site>` in `sites/`, and state why in the pull request. Packages run no install scripts (`.npmrc`).

## The reference of the docs

The pages of `docs.cahut.cloud/src/content/docs/reference/` come from the code: the MCP tools as a Cahut serves them to an AI, the operations of the registries, and the commands as `cahut` describes them. `make docs-reference` writes them with [`internal/reference`](../internal/reference/main.go), which owns that folder: never edit its pages by hand. Run it after changing an operation, a schema or a command, and commit the result with the change. CI fails when the committed reference is out of date.

## The languages of cahut.cloud

cahut.cloud is in English at the root and in French under `/fr/`. The pages share their components; their words live in [`cahut.cloud/src/i18n/`](cahut.cloud/src/i18n/), one file per language, and every language follows the shape of `en.ts`. French typography, such as the no-break space before a colon, is set by `i18n/index.ts`: write the French words with plain spaces. The brand page and the docs stay in English.

The header switches between the languages, and between the light and dark themes. The theme follows the system until the visitor picks one, kept in `localStorage`.

## The project pages

The pages of `/project/` come from the community files at the root of the repository, as [ADR 18](../docs/adr/0018-project-pages-from-community-files.md) decides: `GOVERNANCE.md`, `CONTRIBUTING.md`, `SECURITY.md`, `CODE_OF_CONDUCT.md` and `SUPPORT.md`, and `TRADEMARK.md` for the section of the brand page on the name and the logo. The site imports them through the `@repo` alias, which points to the root of the repository, and never copies them:

```astro
---
import { Content, frontmatter } from '@repo/GOVERNANCE.md';
---
```

[`cahut.cloud/src/project/community.ts`](cahut.cloud/src/project/community.ts) says where each file is served, and holds the plugin of the Markdown processor that adapts a file to its page: the title of the file becomes the title of the page, a link to another community file leads to its page, and a link to any other file of the repository opens it on GitHub.

The French pages, under `/fr/project/`, are translations kept in [`cahut.cloud/src/project/fr/`](cahut.cloud/src/project/fr/), one file per community file, with the same name and written like the original: the same links as paths from the root of the repository, and plain spaces before the French punctuation, which the plugin sets as the dictionaries do. The English file is the reference. The roadmap page is written in the site, in both languages, in the dictionaries of `src/i18n/`.

## The legal pages

The legal notice, at `/legal/`, and the privacy policy, at `/privacy/`, cover both sites. They are Markdown files of the site, in [`cahut.cloud/src/legal/en/`](cahut.cloud/src/legal/en/), with their translations of the same name in [`cahut.cloud/src/legal/fr/`](cahut.cloud/src/legal/fr/), served under `/fr/`. The frontmatter of each file gives its title, its description and the date of its last change, to move when the text changes. The footer of both sites links to them. They state what the web server keeps and for how long: a change to its logs or to its statistics changes them too.

## For search engines and AIs

Each site tells robots where its pages are, and tells AIs what Cahut is:

- `robots.txt`, in the `public/` folder of each site, lets every robot read every page and names the sitemap.
- The sitemap, at `/sitemap-index.xml`, is written at each build by [`@astrojs/sitemap`](https://docs.astro.build/en/guides/integrations-guide/sitemap/), which cahut.cloud adds in its `astro.config.mjs` and which Starlight brings to the docs. It lists every page but the 404. On cahut.cloud, a page that exists in both languages lists both, and English as the default, as its `<head>` does.
- `llms.txt`, in the format of [llmstxt.org](https://llmstxt.org), says what Cahut is and where to read more. The one of cahut.cloud is written by hand, in [`cahut.cloud/public/llms.txt`](cahut.cloud/public/llms.txt): its sentences follow the [README](../README.md), so change them together. The one of the docs is written at each build by [`docs.cahut.cloud/src/pages/llms.txt.ts`](docs.cahut.cloud/src/pages/llms.txt.ts), from the sidebar, in [`docs.cahut.cloud/src/sidebar.ts`](docs.cahut.cloud/src/sidebar.ts), and from the title and the description of each page. Every page names the file of its site in a `<link rel="describedby">`.

Both `llms.txt` files stay in ASCII, because the web server sends a `.txt` file without a charset: the build of the docs fails on any other character in the title or the description of a page.

## The brand

The brand has one source: [`docs/charte-graphique`](../docs/charte-graphique/README.md). The sites never copy its files: they import them through the `@charte` alias, which the `@cahut/brand` integration maps to that folder.

```astro
---
import '@charte/tokens/cahut-fonts.css';
import '@charte/tokens/cahut-tokens.css';
import logo from '@charte/logos/cahut-logo-horizontal.svg?url';
---
```

The integration also serves the favicons and the web manifest of `docs/charte-graphique/logos/favicon` at the root of each site. Colors, type, spacing, radii and shadows come from the tokens: never retype a value.

## Deployment

The [Sites workflow](../.github/workflows/sites.yml) builds both sites for every pull request that touches them or the brand. On `main`, it uploads them to the web server with rsync over SSH, into the document root of each domain, and deletes the files that are no longer built. It never deletes a hidden file or folder, such as `.well-known/` or the PHP settings that Plesk keeps there. To upload `main` again without a change, run the workflow from the Actions tab.

Each site carries an `.htaccess` file in its `public/` folder: it tells Apache to answer a missing address with the `404.html` of the site. A web server that does not read `.htaccess` files needs the same rule in its own settings, such as `error_page 404 /404.html;` for nginx. Like every hidden file, it stays on the server once the sites no longer build it: remove it there too.

The upload stays off until the repository's variables name the server. To turn it on, on the server:

1. Serve `cahut.cloud` and `docs.cahut.cloud` as static sites over HTTPS, and redirect `www.cahut.cloud` to `cahut.cloud`.
2. Give the system user of these sites an SSH shell that can run rsync.
3. Copy [`deploy-command.sh`](deploy-command.sh) to that user's `~/.ssh/`, executable. It is the key's forced command: the key can then only upload into `httpdocs/` or `docs.cahut.cloud/` with rsync, with no shell.
4. Add the public half of a new key, used for nothing else, to that user's `~/.ssh/authorized_keys`, behind that command:

   ```
   command="/var/www/vhosts/cahut.cloud/.ssh/deploy-command.sh",restrict ssh-ed25519 AAAA... sites-deploy
   ```

Then, in the repository's settings on GitHub, under Secrets and variables, Actions:

| Name | Kind | Value |
| --- | --- | --- |
| `SITES_SSH_KEY` | Secret | The private half of that key |
| `SITES_SSH_HOST` | Variable | The server's host name |
| `SITES_SSH_USER` | Variable | The system user of the sites |
| `SITES_SSH_KNOWN_HOSTS` | Variable | The server's host keys, from `ssh-keyscan <host>`, checked against the server |
| `SITES_SSH_PORT` | Variable | The SSH port, if not 22 |
| `SITES_WWW_DIR` | Variable | The document root of cahut.cloud, relative to the user's home, if not `httpdocs` |
| `SITES_DOCS_DIR` | Variable | The document root of docs.cahut.cloud, if not `docs.cahut.cloud` |

The default folders are those of Plesk for a domain and its subdomain. If you change them, change `deploy-command.sh` too.
