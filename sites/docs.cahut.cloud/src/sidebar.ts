// The sidebar of the docs: its groups and the pages of each, in their order.
// astro.config.mjs gives it to Starlight, and pages/llms.txt.ts lists the same
// pages in the same order for the AIs that read the docs.
import type { StarlightUserConfig } from '@astrojs/starlight/types';

export const sidebar: NonNullable<StarlightUserConfig['sidebar']> = [
	{
		label: 'Start here',
		items: [
			{ label: 'Overview', slug: 'index' },
			'start/how-it-works',
			'start/can-and-cannot',
			'start/my-cahut',
			'start/status',
		],
	},
	{
		label: 'Install',
		items: ['install/server', 'install/first-start', 'install/local'],
	},
	{
		label: 'Connect an AI',
		items: ['connect/ai-clients', 'connect/claude-code', 'connect/claude-plugin', 'connect/tokens', 'connect/publish'],
	},
	{
		label: 'Concepts',
		items: [
			'concepts/vocabulary',
			'concepts/cahuts',
			'concepts/rooms-and-windows',
			'concepts/files',
			'concepts/data',
			'concepts/skills',
			'concepts/access',
			'concepts/sharing',
			'concepts/knock-first-and-logbook',
		],
	},
	{
		label: 'Administration',
		items: [
			'admin/console',
			'admin/commands',
			'admin/mail',
			'admin/moderation',
			'admin/service',
			'admin/updates',
			'admin/doctor',
		],
	},
	{
		// Written from the code by make docs-reference.
		label: 'Reference',
		items: [{ autogenerate: { directory: 'reference' } }],
	},
];
