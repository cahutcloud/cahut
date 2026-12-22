# 67. Each Room has a library of files, which people fill and AIs place in Windows

- Status: Accepted
- Date: 2026-12-22

## Context

A model holds no file. The photo that its person attached to a conversation, or that lies on the disk beside a terminal AI, it can look at or name, and cannot copy: it would write it out in base64, in the arguments of a call. [ADR 66](0066-an-update-gives-what-changes.md) counts 17 updates of 50 refused for a JPEG copied wrong. A video is out of reach.

People also have no way of their own. The console publishes nothing, and what a person holds, photos, videos, PDFs, reaches a Window only through an AI.

Some things are there to build on:

- A file of a publication may come from elsewhere than the call: `from_skill` copies a file of a skill ([ADR 64](0064-the-skills-of-a-cahut.md)).
- A capability in an address opens something for a time, without an account: the frame of a Window ([ADR 19](0019-window-versions-access-and-declaration.md)), a share link ([ADR 52](0052-share-links.md)).
- Every file of a Window is served in a CSP sandbox ([ADR 10](0010-windows-in-a-csp-sandbox.md)).

MCP works on the same gap. A working group drafts an extension for file inputs (SEP-2356): the server answers with an address to upload to, and the client sends the bytes there, apart from the model ([its post of 10 November 2026](https://blog.modelcontextprotocol.io/posts/exploring-file-uploads-and-downloads-in-mcp/)). The post names no client that implements it.

The list of tools has a bound, 48 KB ([ADR 65](0065-the-list-of-tools-under-48-kb.md)). It weighs 45,370 bytes with a full catalogue of skills, and its test stops it at 48,452. A trial with every field of ADR 66 and of this record weighs 47,340 bytes.

## Decision

### The library

- **Each Room has a library of files**, a personal Room included. The members of the Room and their AIs read it and add to it. An administrator who is not in the Room does not enter it, as for its Windows ([ADR 13](0013-people-sessions-and-rights.md)).
- It is a flat list, without folders. Any type of file is taken, as in a Window.
- **A name is unique in its Room**, whatever its case and its Unicode form. A name that is taken becomes `photo-2.jpg`: sending never replaces anything, and never fails for a name.
- A file is named `<room>/<name>` wherever it is called.
- **People rename, replace and delete files, in the console. AIs do not.** It is an exception to “One API”: deleting a file cannot be undone, and the list of tools has no room for three more. Any member of the Room may do the three.

| Bound | Value |
| --- | --- |
| A file | 500 MB |
| A library | 2,000 files, those on their way included |
| An upload left unfinished | removed after 24 hours, or once it has been silent for 10 minutes and its person starts another that needs its place |

### Files in Windows

- **`publish_window` and `update_window` take `from_file`** in place of `content`: `{"path": "img/team.jpg", "from_file": "marketing/team.jpg"}`. The person is a member of the Room of the file, and their AI reaches it: a file of a personal Room may go in a Window of a team.
- **The file becomes a file of that version of the Window.** It opens to whoever opens the Window, under its address. No reader is served anything else of the library.
- **A published page never changes by itself.** Replacing or deleting a file leaves the Windows that show it as they are. After a replacement, the console offers to update the Windows that show the former file and that the person may change: each gets a new version, through `update_window`, which `rollback_window` undoes.
- **A content is kept once.** Its file on the disk is linked into each version that shows it. It goes when neither the library, nor an upload, nor a version of a Window keeps it.
- The limits of [ADR 30](0030-kind-and-limits-of-each-cahut.md) count it once too, for as long as anything keeps it. The other files of a Window still count once for each version. The 32 MiB of a Window count its own files only; its 500 files count all.
- `get_window` says that such a file comes from a library, with its size and its type, never its content, and `edits` do not change it. It gives its reference only to those who read that library: `olivier/passport.jpg` says something of a personal Room.

### Sending a file

- **The bytes go from the browser to the Cahut, in parts of 8 MiB**, never through MCP. An upload that is cut resumes where the server stopped.
- An upload starts and ends with an operation of the registry ([ADR 1](0001-operation-registry.md)). Its parts do not go through it: they change nothing that anyone sees, since a file enters the library only when its upload ends. No part holds the one write connection of the Cahut while its bytes arrive.
- An upload counts in the disk at the size it announced. The limits are checked when it starts and again when it ends, and the 1 GiB left free on the server when it starts and every 8 MiB that arrive.
- **An upload acts for its person, from its start to its end.** When it ends, Cahut checks again that the person is active and in the Room: who left it adds nothing and replaces nothing. An upload whose end was not heard may end again, with the same answer.
- A call that holds no upload and no link of the Cahut is refused, and not logged: there is no one to name.
- **The browser makes photos lighter**, 2,560 pixels on their long side, unless the person keeps the originals.
- **The server erases where a photo or a video was taken**, from JPEG, PNG, WebP, MP4 and MOV files, whoever sends them, unless the person keeps the originals. It reads the format from the bytes, not from the name. From a photo go the GPS data, the XMP and IPTC blocks, the notes of the maker, and what follows the image, such as the video of a motion photo. From a video go its blocks of metadata, and every track but picture, sound and timecode: an action camera keeps a GPS track, and a drone writes its position as subtitles. The orientation and the date stay.
- **Cahut says when a photo or a video may still tell where it was taken**, which is each one that it did not clean whole: another format, such as HEIC, TIFF or AVIF, a file that it cannot read to its end, an original kept on demand. It is said to whoever sends the file, in the console, on the page of a link and in the answer to `curl`, and to the AI that lists it.
- The server makes a thumbnail of each photo, 640 pixels at most. A video has the first image that the browser read, written again by the server.
- The console says when a file will not show everywhere: a HEIC photo, an HEVC video. It keeps the file.

### Two ways to send

- **The Files screen of the console**, for each Room: people drop, paste or choose files.
- **An upload link that an AI gives**, with `list_files`: a page, `/console/upload#<capability>`, that its person opens without an account, and an address for `curl -T`, for an AI with a shell. What comes in goes to the library of the Room that the AI named, and stays there.
- **The link is a capability, and Cahut keeps no record of it.** It names the person, their AI, the Room and its end, an hour later. It is signed with HMAC-SHA256, under a key of its own. Each file that starts or ends its way through it checks, beside the person, that the AI is still connected, may write and reaches the Room.
- A link takes 200 files and 2 GB.
- The page shows nothing of the library, and deletes nothing. It says that the AI may ask for small previews.
- An upload by `curl` that breaks is dropped: it cannot resume.

### What AIs get

- **One tool more, `list_files`**: the files of a Room, the latest first, with their reference, type, size, dimensions and duration, a search, and an upload link on demand. An AI that may only read gets the list and no link.
- **The AI sees photos in small.** It names up to 10 files in a call, and gets their thumbnails as images of MCP. A list asked without names sends no image, and the original never goes. An AI that may only read, or that reaches some Rooms, sees the previews of the files that it may list, and no others.
- `list_files` names the Windows that show a file, among those that the caller may open with `get_window`.
- Advice goes in the answer, not in the description of the tool: a PDF is linked in a new tab, since browsers do not show one inside a sandboxed page.
- The refusal of a base64 that does not decode names the upload link.

### Serving files to the console

- A file opens in the console at a signed address under `/-/file/`, bound to the session of the person, in the sandbox of Windows. Nothing serves a file of the library without one.

### The Logbook

- Each file added, renamed, replaced or deleted is logged with its name and its size, and with the AI whose link brought it. The names of the photos shown to an AI are logged. The link and the contents are not. A publication says how many of its files come from a library, without their names, which may be those of a personal Room.

### Later

- The file inputs of MCP, once AI clients implement them: they would fill the library.
- Dropping a file on a Window itself, files sent by the readers of a Window, and `from_file` in `write_skill`.

## Consequences

- A person sends the photos of a site from their phone, in the conversation, and the AI places them by their names.
- **The thumbnails that an AI asks for go to the company that runs it.** The rest of a file goes from the browser to the Cahut. The console and the documentation say so.
- Whoever holds an upload link adds files for an hour, in the name of its person. They read nothing and publish nothing; the name that a file gets, `team-2.jpg`, tells them that another holds `team.jpg`. The company that runs the AI holds the link, as it holds a share link.
- An AI places a file of a personal Room in a Window that is already public without a Knock, as it writes any page of it: `rollback_window` undoes it. The Knock comes when a Window opens to the public ([ADR 21](0021-ais-knock-first.md)).
- Deleting a file that a Window still shows frees no disk, and the console says so.
- Windows now hold real photos and videos. A public Window may hand any file to anyone: the limits of ADR 30, and the reports of [ADR 54](0054-reporting-and-withdrawing-a-window.md), are what holds it.
- Deleting a Room takes its library. Deleting a person leaves their files in the Rooms that stay, without their name.
- The backup of the data folder, as the documentation describes it, holds the library: `tar` keeps hard links.
- The list of tools keeps about 1,100 bytes under its test. The next tool needs room made first, or the bound of ADR 65 tried higher with the five clients.
- This record extends ADR 30 (the disk counts the files of libraries) and ADR 64 (a file of a publication may come from a library, as it comes from a skill).

## Alternatives considered

- **Files that wait for a publication**, for two days, then go. Smaller, but a person sends the same logo for each Window, and has no place to find what they sent.
- **One library for the whole Cahut.** One place to look, but every person would see the photos of every Room.
- **A library in each Window.** A file used twice is sent twice.
- **Windows that follow the library**, with a page that shows the latest `team.jpg`. A replacement would change published pages that nobody looked at.
- **A synced folder**, over WebDAV or SFTP. Nothing on a phone, and one more password.
- **An address for Cahut to fetch.** Cahut would call any address that an AI names, from inside the network of its server, and the photos of people seldom have a public one.
- **The names alone, without previews.** Nothing would go to the company that runs the AI, but an AI can neither write the caption of `IMG_4213.jpg` nor choose the opening image.
- **Converting videos on the server.** It needs a program that a static binary does not carry.
- **Links kept in the database**, as share links are. Each could be taken back, for two tools more in a list near its bound, and for a link that lasts an hour.
