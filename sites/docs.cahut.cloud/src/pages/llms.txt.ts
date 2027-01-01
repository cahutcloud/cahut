// What Cahut is and where each page of these docs is, for the AIs that read
// them, in the format that llmstxt.org describes: a title, a summary, what to
// know before the links, then the links by section. The pages come in the
// groups and the order of the sidebar (../sidebar.ts), each with the title and
// the description of its own frontmatter: the file follows the docs without
// anyone keeping it.
//
// The summary is the one of the llms.txt of cahut.cloud, in its public/
// folder: change both together, and with the README.
import type { APIContext } from 'astro';
import { getCollection, type CollectionEntry } from 'astro:content';
import { sidebar } from '../sidebar';

type Item = (typeof sidebar)[number];
type Page = CollectionEntry<'docs'>;

// Before the pages: what Cahut is, what these pages cover, and the words they use.
const about = [
	'# Cahut documentation',
	'',
	'> Cahut is a self-hosted, open source home to publish and share what AIs make: documents, slide decks, dashboards and small apps, as pages at your address on your own server. Claude, ChatGPT, Mistral Vibe and other MCP clients publish to it over MCP, and you share a link instead of sending a file.',
	'',
	'These pages say how to install Cahut on a server, connect an AI client, publish and share Windows, and administer a Cahut, and give the reference of its MCP tools, its operations, its command line and its HTTP API. They describe what works in the latest release, and say so when something comes later.',
	'',
	'The words of the house:',
	'',
	'- Cahut: an instance on your server, at its own domain. One server can hold several.',
	'- Room: a personal or team space, with its members, at `<domain>/<room>`.',
	'- Window: a living page, such as a document, a deck, a dashboard or an app, at `<domain>/<room>/<window>`. Today it is HTML and its files: its scripts run in the browser of its reader, and no code of a Window runs on the server.',
	'- Key: the password that opens a protected Window.',
	'- Knock first: the rule that an AI asks before any action it cannot undo, and a person approves or declines it in the console.',
	'- Logbook: the record of every call of an AI and of every change that a person makes, with who acted, on whose behalf, what they did and with what result.',
];

// After the pages: what lives outside the docs.
const project = [
	'## Project',
	'',
	'- [The website](https://cahut.cloud/llms.txt): The llms.txt of cahut.cloud, which says how to start, and where the security and the project pages are.',
	'- [Source code](https://github.com/cahutcloud/cahut): The repository on GitHub, with the README, the releases and the architecture decision records.',
	'- [Security policy](https://cahut.cloud/project/security/): How to report a vulnerability, privately, and what to expect.',
	'- [Support](https://cahut.cloud/project/support/): Where to ask for help.',
];

/** Words on one line, as an entry of a list takes them. */
const line = (words: string): string => words.replace(/\s+/g, ' ').trim();

export async function GET({ site }: APIContext): Promise<Response> {
	// A draft is not built for the site: a link to it would lead nowhere.
	const pages = await getCollection('docs', ({ data }) => !data.draft);

	const find = (slug: string): Page => {
		const page = pages.find(({ id }) => id === slug);
		if (!page) throw new Error(`The sidebar names "${slug}", a page that the docs do not have.`);
		return page;
	};

	/**
	 * The pages of a folder, as the sidebar orders them: by the order that
	 * their frontmatter gives, then by address.
	 */
	const under = (directory: string): Page[] => {
		const order = (page: Page) => page.data.sidebar.order ?? Number.MAX_VALUE;
		return pages
			.filter((page) => page.id.startsWith(`${directory}/`) && !page.data.sidebar.hidden)
			.sort((a, b) => order(a) - order(b) || a.id.localeCompare(b.id, 'en'));
	};

	/**
	 * The link to a page, under the label that the sidebar gives it or else
	 * its title, followed by its description.
	 */
	const link = (page: Page, label = page.data.title): string => {
		const address = new URL(page.id === 'index' ? '/' : `/${page.id}/`, site);
		const description = page.data.description ? `: ${line(page.data.description)}` : '';
		return `- [${line(label)}](${address})${description}`;
	};

	/**
	 * The links of an item of the sidebar: a page, the pages of a folder,
	 * another address, or a group inside a group.
	 */
	const links = (item: Item): string[] => {
		if (typeof item === 'string') return [link(find(item))];
		if ('link' in item) return [`- [${line(item.label)}](${new URL(item.link, site)})`];
		if ('autogenerate' in item) return under(item.autogenerate.directory).map((page) => link(page));
		if ('slug' in item) return [link(find(item.slug), item.label)];
		return item.items.flatMap(links);
	};

	// A section for each group of the sidebar, under its label.
	const sections = sidebar.flatMap((group) => {
		if (typeof group === 'string' || !('items' in group)) {
			throw new Error('llms.txt lists the pages by the groups of the sidebar: give every page of src/sidebar.ts a group.');
		}
		return [`## ${group.label}`, '', ...group.items.flatMap(links), ''];
	});

	const lines = [...about, '', ...sections, ...project];

	// The web server gives a .txt file no charset, and a client may then read
	// anything but ASCII wrong: the file stays in ASCII, the titles and the
	// descriptions of the pages included.
	const stray = lines.find((words) => /[^\x20-\x7e]/.test(words));
	if (stray) {
		throw new Error(
			`llms.txt is served without a charset and stays in ASCII. Write this line in ASCII, in the frontmatter of its page: ${stray}`,
		);
	}

	return new Response([...lines, ''].join('\n'), { headers: { 'Content-Type': 'text/plain; charset=utf-8' } });
}
