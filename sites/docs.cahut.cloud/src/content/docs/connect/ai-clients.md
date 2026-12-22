---
title: Connect an AI client
description: Give an AI client the address of your Cahut, sign in, and choose the Rooms it reaches and whether it may publish. For claude.ai, Claude Desktop, Mistral Vibe, ChatGPT, Gemini and other MCP clients with OAuth.
---

An AI client connects to a Cahut with its address alone: `https://cahut.example.com/mcp`. The client sends you to the console of the Cahut, where you sign in and choose what it may do. Then it acts for you, within what you granted, and every call it makes goes to the Logbook.

This works with the MCP clients that sign in with OAuth: claude.ai, Claude Desktop, Claude Code, Mistral Vibe, ChatGPT, Gemini and others. For a client that cannot, such as a script, use a [personal token](/connect/tokens/).

## Which plans work

An AI client publishes to a Cahut when its plan lets it add an MCP server of your choice and call the tools that change something. Claude, Mistral Vibe and ChatGPT do on every plan, their free plans included. Gemini does in the United States, with a personal Google Account.

| Client | Plans |
| --- | --- |
| Claude | Every plan, Free included. The Free plan holds one custom connector |
| Mistral Vibe, formerly Le Chat | Every plan, Free included. Only an administrator of the account adds a connector: on the Free, Pro and Student plans, its owner |
| ChatGPT | Every plan, Free included, on the web. In a workspace of Business, Enterprise or Edu, its administrators choose who adds a custom MCP server |
| Gemini | In the United States, from 18, with a personal Google Account: not a work or school one. Google opens custom apps little by little |

This table follows the help of [Anthropic](https://support.claude.com/en/articles/11175166), [Mistral](https://docs.mistral.ai/vibe/work/connectors/mcp-connectors), [OpenAI](https://developers.openai.com/api/docs/guides/custom-mcp-server) and [Google](https://support.google.com/gemini/answer/17209137) on 15 November 2026. Plans change: the help of each client has the last word.

## Add the Cahut to your client

The address to give is on the **AIs and access** screen of [the console](/admin/console/), ready to copy.

| Client | Where |
| --- | --- |
| claude.ai, Claude Desktop | Customize, Connectors, Add, then Add custom connector: a name and the address of the Cahut, then Continue. Claude detects OAuth by itself: select Add, then Connect |
| Claude Code | `claude mcp add --transport http cahut https://cahut.example.com/mcp`, then `/mcp` and Authenticate. See [Connect Claude Code](/connect/claude-code/) |
| Mistral Vibe | Context, Connectors, New connector, then New custom connector: a name without spaces, such as `cahut`, and the address of the Cahut as its server. Vibe finds OAuth by itself, and Add connector sends you to the Cahut |
| ChatGPT | On the web, Plugins, Add, then Add custom MCP server: a name and the address of the Cahut as its server URL, with OAuth, already chosen. Tick the box that says you understand, then Create as a plugin. If Add custom MCP server is missing, turn on Developer mode under Settings, Security and login, then come back |
| Gemini | On the web, Settings & help, Connected Apps, then Add a custom app: the address of the Cahut as its MCP server URL. Gemini registers with the Cahut by itself: leave its advanced settings empty. Once added, the app serves on phones too |
| Others | The address of the Cahut. The client finds the rest by itself |

Films of 45 seconds on YouTube show these steps, from the console to the connected AI: [Claude](https://www.youtube.com/watch?v=am2iBk5AX0U) and [Mistral Vibe](https://www.youtube.com/watch?v=I_2rw66sR5s), and in French, [Claude](https://www.youtube.com/watch?v=QtWHG6qjjKw) and [Mistral Vibe](https://www.youtube.com/watch?v=vWm_Wy6qS2Q).

A Cahut on my.cahut.cloud needs no address in claude.ai and Claude Desktop: [My Cahut](https://claude.ai/directory/my-cahut) is in the directory of connectors of Claude, under Customize, Connectors, Discover. Search for it, then select **Connect**. See [Try Cahut on My Cahut](/start/my-cahut/).

The client opens a page of the console in your browser, at `https://<domain>/console/oauth/authorize`. The servers of the client, and your browser, reach the Cahut on port 443 only.

ChatGPT does not connect to a Cahut at the IP address of its server: its servers never call the Cahut, and ChatGPT says that it cannot find the OAuth settings. [Move the Cahut to a domain](/install/server/#without-a-domain) first, then add it to ChatGPT at its new address.

Every client gets the same tools. Each tool has a title, such as *Publish a Window*, and says whether it only reads: ChatGPT shows the title when it asks you to confirm a call that changes something, and Mistral Vibe lets you allow each tool always or ask each time. That confirmation comes on top of [Knock first](/concepts/knock-first-and-logbook/#knock-first), which no client can skip.

## Skills in each client

The [skills](/concepts/skills/) of a Cahut reach every client through two tools, `find_skills` and `get_skill`, and the description of `find_skills` names the skills of the Cahut. Whether an AI reads the skill that fits a task by itself depends on its client: in the trials of November 2026, Claude Code and Mistral Vibe in the terminal did, and ChatGPT did when the app of Cahut was picked in the message. claude.ai and Codex wrote without calling Cahut.

With those, name the skill, as in "Follow the skill relance-facture", or paste in the instructions of your AI the line that the **Skills** screen of the console gives. The skills for every Window need neither: an AI that has not read them cannot publish a Window.

ChatGPT keeps its own copy of the list of tools, and so of the catalogue. When a skill is added after you connected Cahut, or when a release of Cahut changes the tools, refresh that copy: in **Settings**, **Plugins**, open the app of Cahut, then **Manage app** and **Refresh tools**.

## Files in each client

An AI sees a photo that you attach to a conversation, but it does not hold the file, and cannot send it to Cahut. Ask it for the page: it gives you a link where you send your files, on any device. An AI with a terminal, such as Claude Code, sends the files of your computer itself. See [Files](/concepts/files/#send-files).

The AI may ask for small previews of the photos and videos in your Rooms, to choose among them and to write their captions. They go to the company that runs it: see [What goes to the company that runs your AI](/concepts/files/#what-goes-to-the-company-that-runs-your-ai).

## Consent

If you are not signed in to the console, you sign in first. Then the console shows:

- **Who asks**: the name of the AI client, as it gives it, and the host the browser goes back to once you answer, such as `claude.ai`. Some clients, such as Claude Code, claude.ai and ChatGPT, describe themselves in a document on their own site, and the console names that site. A client that registered by itself could have chosen any name: connect it only if you started from it.
- **What it may do**: read and publish, which is everything you can do in your Rooms, or read only, which is your Rooms, their Windows, their files and the Logbook. A client that asks for read access cannot get more.
- **Where**: all your Rooms, including those you join later, or a list of them.

**Connect** sends the browser back to the client, which receives its tokens. **Refuse** sends it back with nothing.

An AI never gets more than its person: if you leave a Room, or an administrator disables you, it loses that too. An AI limited to some Rooms does not see the others, cannot publish in them and cannot create a Room. An AI that may only read sees only the tools that read.

## Connected AIs

**AIs and access** lists your connected AIs: the client, what it may do, its Rooms, when it last acted and its state. **Change** sets what it may do and where, as on the consent screen. **Disconnect** cuts one off: its next call is refused.

An AI can ask for more itself, such as write access or another Room, with [`set_ai_reach`](/reference/mcp-tools/#set_ai_reach): it [knocks first](/concepts/knock-first-and-logbook/#knock-first), and gets it once you approve. An AI that may only read is offered this tool too, for that. Narrowing what it reaches, it does at once.

| State | What it means |
| --- | --- |
| Active | The AI can act |
| Expired | The AI has not been used for 30 days: connect it again |
| Disconnected | You, an administrator, or the client itself ended the connection |

An administrator of the Cahut sees the connected AIs of others too, and can disconnect them.

Each connection is in the Logbook: your consent, every call the AI makes, under its name and the person it acts for, such as `Claude Code (claude-code 2.1.307) for you`, and the end of the connection.

## For the developers of clients

Each Cahut is its own OAuth 2.1 authorization server, as the [MCP authorization specification](https://modelcontextprotocol.io/specification/2026-07-28/basic/authorization) asks:

| What | Where |
| --- | --- |
| Protected resource metadata (RFC 9728) | `https://cahut.example.com/.well-known/oauth-protected-resource/mcp` |
| Issuer | `https://cahut.example.com` |
| Authorization server metadata (RFC 8414) | `https://cahut.example.com/.well-known/oauth-authorization-server` |
| Token, registration, revocation | `https://cahut.example.com/oauth/token`, `/oauth/register`, `/oauth/revoke` |
| Authorization | `https://cahut.example.com/console/oauth/authorize`, a page of the console |

Everything is on port 443. The servers of a client call the endpoints of the protocol, and the person's browser opens the authorization page, in the console.

- Clients register with a Client ID Metadata Document or by dynamic registration (RFC 7591). Both make public clients, which authenticate with `none`: there is no client secret. A metadata document may prefer another method, such as `private_key_jwt` for ChatGPT, as long as it lists `none` in `token_endpoint_auth_methods_supported`.
- Cahut fetches a metadata document as `Cahut/<version>`, from public addresses only, and keeps it in memory for an hour. It also keeps the last valid copy of each document a person connected: when the document no longer answers, the copy stands in for 30 days. A document that answers but is invalid is refused.
- Authorization codes need PKCE with S256, live 5 minutes and are used once.
- Access tokens start with `cahut_oat_` and live one hour. Refresh tokens start with `cahut_ort_` and live 30 days; each refresh replaces the refresh token. A refresh token used twice ends the connection.
- The scopes are `read` and `write`, and `offline_access` for the refresh token, which every connection has. A token granted `write` states `read write offline_access`, and one granted `read` states `read offline_access`. The resource is `https://cahut.example.com/mcp`; a token of one Cahut opens nothing in another.
- Redirect URIs match exactly, except loopback addresses in `http`, whose port may change.

[ADR 16](https://github.com/cahutcloud/cahut/blob/main/docs/adr/0016-oauth-for-ai-clients.md) and [ADR 17](https://github.com/cahutcloud/cahut/blob/main/docs/adr/0017-oauth-endpoints-on-port-443.md) give the details. The service logs each request to these endpoints, with its status and the error of a refused one: `journalctl -u cahut` shows them while a client connects.
