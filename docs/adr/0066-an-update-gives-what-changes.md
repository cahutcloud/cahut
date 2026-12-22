# 66. An update gives a Window only what changes

- Status: Accepted
- Date: 2026-12-22

## Context

`update_window` replaces every file of a Window ([ADR 19](0019-window-versions-access-and-declaration.md)): an AI that changes one word gives all the files again, and the declaration with them. A file that is not text goes in base64, in the arguments of the call.

The arguments of a call are JSON that the model writes, one token after another. A page of 200 KB is written out again for every change, and an image reaches Cahut only if the model writes its base64 without a fault.

The Logbook of a hosted Cahut shows the cost. Of its 200 latest calls, from 17 November to 2 December 2026:

- 50 were `update_window`, and 22 of those were refused: 17 for a JPEG whose base64 did not decode, 3 for a call without files or without `index.html`, as if an update took only what changes, and 2 for the SQL of a migration.
- Of 8 `rollback_window`, 4 came from an AI, each within a minute of an update that had taken a Window from 13 or 15 files down to 3 to 7. The path is the same each time: an update refused for the base64 of an image, an update that passes with most files left out, and the rollback.
- One Window of 3 files went from 149 to 200 KB in five versions over six hours. Its AI wrote 874 KB in all, and the last version, which differs in size from the one before by 97 bytes, cost 200 KB.

`write_skill` already takes only what changes: it adds or replaces the files it is given, removes those it names, and the skill keeps the others ([ADR 64](0064-the-skills-of-a-cahut.md)).

## Decision

### An update gives what changes

- **The new version of a Window is made from its current one.** `update_window` takes three lists, each optional, and every file that they do not name stays as it is:

  | Field | What it does |
  | --- | --- |
  | `files` | Adds a file, or replaces the one at its path, as for `publish_window` |
  | `edits` | Changes text inside a file that stays |
  | `remove` | Takes away the files at these paths |

- A path goes in one list only. A call that gives no list and no declaration is refused, with what to call: `retitle_window` changes a title, a description and tags without a new version.
- **The version that results is checked whole**, as a publication is: 500 files and 32 MiB at most, an `index.html`, no two paths that differ by their case alone, no path that is both a file and a folder. A path to remove that the Window does not hold refuses the call.
- **A file that stays is not written again.** The new version links to it on the disk, with a hard link, and no version changes once it is written: an update costs the disk what it changes. Where the file system has no hard links, Cahut copies.
- The rest of ADR 19 holds. The address stays, the current version becomes the previous one, the one before goes, and `rollback_window` swaps the two. After a rollback, an update starts from the version that the rollback made current.

### Changes inside a file

- **An edit names a file, a text to find and the text that takes its place**: `{"path", "find", "replace", "all"}`. `find` is exact text, not a pattern. The file holds it once; or the edit sets `all`, and every occurrence changes. Without `replace`, the text goes.
- Edits apply in the order of the call, each to what the ones before it left. Several may change one file. A call takes 500 edits at most, and the files that they search add up to 256 MiB at most, counted once for each edit: they are read while the one write connection of the Cahut is held.
- **An edit that does not apply refuses the whole call**, and says which one and why: the Window does not hold the file, the file does not hold the text, or holds it several times, and how many. No version is made by halves.
- An edit changes a text file, one that `get_window` gives as text: HTML, CSS, JavaScript, JSON, SVG and the like, in UTF-8. Any other file is given whole.

### The declaration stays

- **`declaration` becomes optional in `update_window`.** Without it, the new version keeps the declaration of the current one: its scripts, its origins, its forms and its data, with no new migration. With it, the declaration is replaced whole, as before.
- A call may give a declaration and no file: the files stay, and the pages get another policy, or their database new tables ([ADR 56](0056-a-database-for-each-window.md)).
- A version published before ADR 19 has no declaration to keep: an update of it still gives one. `publish_window` asks for a declaration, as before.
- **An update knocks first for the same calls as before**: when its declaration lets anyone change or delete the rows of a public Window (ADR 56). An update that gives no declaration does not knock.
- An update names the skills it follows in `follows`, and Cahut checks them, as before (ADR 64).

### Reading some files

- **`get_window` takes `paths`**, and gives the content of those files only.
- **With `include_content`, it gives the content of the text files.** A file that is not text comes with its size and its type, and with its content, in base64, only when `paths` names it.
- A call that asks for more than 4 MiB of contents is refused, and says to name fewer files.

### The Logbook

- An update says what it did: its version, as today, then how many files it wrote, edited and removed, and how many stayed. It keeps no content, and no text of an edit.

### Later

- More than two versions: with files shared between versions, an older one costs what it changed.
- A guard on the version that an update starts from, for two AIs, or a person and an AI, that change one Window at the same time.
- Reading a part of a large file, and moving a file without its bytes.

## Consequences

- An AI changes a line of a page by sending that line. The last version of the Window above would have cost what it changed, not 200 KB.
- **A file left out of an update stays published.** Until now it went. An AI that counted on it leaves an old page at its address: `remove` takes it away, and `get_window` lists what a Window holds. A client that keeps the list of tools of before still works: it gives every file and a declaration, and each replaces the one that was there.
- Two versions that share a file count it twice in the limits of [ADR 30](0030-kind-and-limits-of-each-cahut.md), which count contents, and once on the disk. The limits err on the safe side.
- A Knock is approved up to a day after its call, and runs then on the version that is current: an edit whose text has gone fails it, and the Knock says why.
- The instructions of MCP, the skill for Claude ([ADR 22](0022-house-style-of-each-cahut.md)) and the documentation stop telling AIs to give every file again. They say to give what changes, and to read a file before editing a text that the AI did not write.
- The fallback of the [V0 plan](../plan-v0.md) for heavy decks, a publication in several calls, is dropped: each call would still carry what the model writes.
- This record supersedes ADR 19 in part: an update no longer replaces every file, nor asks for a declaration each time.

## Alternatives considered

- **A second tool, such as `edit_window`**, beside an `update_window` that still replaces everything. Nothing changes for the calls of today, but the tool that AIs reach for first keeps the costly meaning, two tools make a version in two ways, and the list of tools takes one more.
- **A field that asks for the merge**, such as `keep: true`, with the replacement as the default. The default would stay the one that loses images when an AI forgets the field, which is what the Logbook shows.
- **A diff in the unified format.** Shorter for large changes, but models get its line numbers and its context wrong, and a diff that applies by halves is worse than none. Exact text is what models already write for the editors of code.
- **Edits by line or by offset.** A page is often one long line, and the numbers move with each edit.
- **A pattern in `find`.** More reach, at a cost that is hard to bound, and with escapes that models get wrong.
- **A store of contents by their hash**, shared by every version of every Window. It would share more, and need a collection of what nothing names any more; hard links share between two versions with the file system alone.
- **Copying the files that stay** into each version. No link to reason about, but an update of a Window with photos writes them all again.
