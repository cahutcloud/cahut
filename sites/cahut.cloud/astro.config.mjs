// @ts-check
import { satteri } from '@astrojs/markdown-satteri';
import sitemap from '@astrojs/sitemap';
import brand from '@cahut/brand';
import { defineConfig } from 'astro/config';
import { legalPagesInFrench } from './src/legal/legal';
import { communityPages, repository } from './src/project/community';

export default defineConfig({
	site: 'https://cahut.cloud',
	integrations: [
		brand(),
		// The sitemap, at /sitemap-index.xml, which robots.txt names: every page
		// but the 404. A page that exists in English and in French, under /fr/,
		// lists both, and English again as the default, as its head does
		// (src/layouts/Base.astro).
		sitemap({
			i18n: { defaultLocale: 'en', locales: { en: 'en', fr: 'fr' } },
			serialize(item) {
				const links = item.links ?? [];
				const english = links.find((link) => link.lang === 'en');
				return english ? { ...item, links: [...links, { lang: 'x-default', url: english.url }] } : item;
			},
		}),
	],
	// The project pages are built from the community files at the root of the
	// repository, imported as @repo/<FILE>.md (ADR 18). The legal pages are
	// Markdown files of the site, in English and in French.
	markdown: { processor: satteri({ mdastPlugins: [communityPages, legalPagesInFrench] }) },
	vite: { resolve: { alias: [{ find: '@repo', replacement: repository }] } },
	server: { port: 4321 },
});
