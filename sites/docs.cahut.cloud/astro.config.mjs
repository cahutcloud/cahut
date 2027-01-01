// @ts-check
import starlight from '@astrojs/starlight';
import brand from '@cahut/brand';
import { defineConfig } from 'astro/config';
import { sidebar } from './src/sidebar';

export default defineConfig({
	site: 'https://docs.cahut.cloud',
	integrations: [
		brand(),
		starlight({
			title: 'Cahut docs',
			description: 'Install Cahut on your server, connect your AIs over MCP, and share what they make by link.',
			logo: {
				light: '@charte/logos/cahut-logo-horizontal.svg',
				dark: '@charte/logos/cahut-logo-horizontal-inverse.svg',
				replacesTitle: true,
			},
			favicon: '/favicon.svg',
			head: [
				{ tag: 'link', attrs: { rel: 'icon', href: '/favicon.ico', sizes: '32x32' } },
				{ tag: 'link', attrs: { rel: 'apple-touch-icon', href: '/apple-touch-icon.png' } },
				{ tag: 'link', attrs: { rel: 'manifest', href: '/site.webmanifest' } },
				// For the AIs that read the docs: what Cahut is and where each page is,
				// in the file and by the link that llmstxt.org describes.
				{ tag: 'link', attrs: { rel: 'describedby', href: '/llms.txt' } },
			],
			social: [{ icon: 'github', label: 'GitHub', href: 'https://github.com/cahutcloud/cahut' }],
			// The footer links to the legal notice and the privacy policy of cahut.cloud.
			components: { Footer: './src/components/Footer.astro' },
			customCss: ['@charte/tokens/cahut-fonts.css', '@charte/tokens/cahut-tokens.css', './src/styles/cahut.css'],
			expressiveCode: {
				styleOverrides: { borderRadius: 'var(--radius-md)' },
			},
			// The groups and their pages are in src/sidebar.ts, which llms.txt follows too.
			sidebar,
		}),
	],
	server: { port: 4322 },
});
