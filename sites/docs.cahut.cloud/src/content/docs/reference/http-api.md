---
title: "HTTP API"
description: "The API of the console: the operations of a Cahut and of its server over HTTP, with a session."
sidebar:
  order: 4
---

<!-- Generated from the code by make docs-reference: do not edit. -->

Each Cahut serves the API of its console under `/console/api/` of its domain, next to the console itself at `/console/`. Every domain of the server serves the API of the console of the server under `/server/api/`, next to that console at `/server/`. The consoles use these APIs and nothing else, and AIs reach the same operations over [MCP](/reference/mcp-tools/): there is one registry of [operations](/reference/operations/).

## Calls

| Route | What it runs |
| --- | --- |
| `POST /console/api/<operation>` | An operation of the Cahut of the domain |
| `POST /server/api/<operation>` | An operation of the server, for its administrators |
| `POST /server/api/cahuts/<domain>/<operation>` | An operation that serves the server, in the Cahut of that domain, for the administrators of the server |

The body of the request is the input of the operation, in JSON, and the body of the response its output, with the same names and schemas as the MCP tools. Fields that the operation does not know are refused. The API takes `POST` only, reads included, and answers no CORS preflight.

```bash
curl -X POST https://cahut.example.com/console/api/list_rooms \
  -H "Authorization: Bearer <session token>" -d '{}'
```

## Sessions

The operations that sign in take no session: `sign_in` and `activate_account`, at both routes. They return a session token, which every other call sends in the header `Authorization: Bearer <token>`. The API reads no cookie.

| Token | Whose session | Where it holds |
| --- | --- | --- |
| `cahut_ses_…` | A person of the Cahut | The Cahut that holds the person |
| `cahut_adm_…` | An administrator of the server | The domain where it opened, for the server and for every Cahut that it names |

A session ends 7 days after its last use, and 30 days after it opened in any case. Personal tokens, which start with `cahut_pat_`, are for AIs over MCP: the API refuses them.

## Sending files

The files of the library of a Room come in parts. `start_upload` takes the name and the size of a file, with a session, and returns the secret of an upload. Whoever holds the secret sends the bytes in order, without a session, then calls `finish_upload`, which puts the file in the library, or `cancel_upload`.

An AI that may write gets an upload link from `list_files`, for 60 minutes. Whoever holds it sends up to 200 files and 2 GB to its Room, without a session: `start_link_upload` starts each as `start_upload` does, and the rest is the same. An AI with a shell sends a whole file in one request, which answers in plain text.

```bash
curl -T team.jpg https://cahut.example.com/-/upload/<link>/
```

| Route | What it does |
| --- | --- |
| `PUT /-/upload-part/<upload>?offset=<n>` | Adds the body of the request to the file, from the byte `n`, which is how many the Cahut received |
| `GET /-/upload-part/<upload>` | Says how many bytes the Cahut received, to go on after a cut |
| `PUT /-/upload-part/<upload>/thumbnail` | Gives the first image of a video, a JPEG of 512 KiB at most |
| `PUT /-/upload/<link>/<name>` | Sends a whole file through an upload link. A file that stops before its end leaves nothing |

The first three answer `{"received": 3145728}`, with `error` and `code` when they fail. A part has the size that suits its sender, 8 MiB as `start_upload` advises, and as long as it takes: the server cuts it once no byte came for 60 seconds, and keeps what arrived. It answers 409 Conflict to a part that starts elsewhere than where the upload stands, or that comes during another one, and 503 Service Unavailable when it stops: go on from `received`. An upload left unfinished is erased after 24 hours, or sooner when another upload of the same person needs its place, once it has been silent for 10 minutes.

## Errors

A failed call answers with a status and a body such as `{"error": "invalid input: title is empty"}`. The message says what to change. An internal error says only that it happened: the Logbook keeps the details.

| Status | When |
| --- | --- |
| 400 Bad Request | The input is invalid |
| 401 Unauthorized | The session is missing, unknown or ended, holds at another domain, or is a session of the other console |
| 403 Forbidden | The caller may not do this |
| 404 Not Found | The operation, or what it names, does not exist, or the caller may not see it |
| 405 Method Not Allowed | The request is not a `POST` |
| 409 Conflict | The operation needs the approval of a person, which only AIs meet |
| 413 Request Entity Too Large | The body is larger than 1 MiB |
| 421 Misdirected Request | The domain is not that of a Cahut of the server |
| 429 Too Many Requests | Too many sign-ins: from one address, 10 at once, then one every 6 seconds; for one handle, 10 refused from one address or 100 from everywhere in 15 minutes, where a sign-in refused during a wait does not count; or too many calls that send files from one address, 2000 at once, then 10 a second. An IPv6 address counts with its /64 |
| 500 Internal Server Error | Anything else |

A refusal that people meet in the console gives its code too, which never changes, and the values of its message, as in `{"error": "invalid input: the password has 9 characters: use at least 15", "code": "password_too_short", "values": {"length": 9, "limit": 15}}`. The console says it in the language of its person. A program tells these refusals apart by their code: the wording of a message may change.

| Code | Values | Message |
| --- | --- | --- |
| `account_deletion_off` |  | The administrators of this Cahut keep accounts: ask one of them to delete yours |
| `account_disabled` |  | This account is disabled: an administrator of the Cahut can enable it |
| `account_handle_mismatch` |  | This is not your handle: type it as you sign in with it |
| `account_rooms_shared` | `rooms`, `count` | Other people are members of {count} of the Rooms that you alone own, {rooms}: make another person an owner of each, or delete it, first |
| `activation_link_gone` |  | This activation link is unknown, used or expired: ask an administrator of the Cahut for a new one |
| `cahut_disk_limit` | `used`, `added`, `limit`, `remedy`, `ask` | This Cahut keeps {used}, and {added} more would take it past its limit of {limit}, set by the administrators of its server: {remedy}, or {ask} |
| `cahut_disk_no_room` | `added`, `remedy`, `ask` | This Cahut has no room for {added} more, under the limit that the administrators of its server set: {remedy}, or {ask} |
| `cahut_needs_an_admin` |  | The Cahut needs an administrator: make another person one first |
| `cahut_not_on_server` | `domain` | No Cahut at {domain} on this server: list_domains gives them |
| `cahut_suspended` |  | This Cahut is suspended by the administrators of its server: it keeps everything it holds, and nothing in it can be read or changed until they resume it. Ask the administrators of the Cahut, or, for an AI, tell the person you act for |
| `content_lost` |  | The server does not hold what this file was any more: ask the user to replace it |
| `description_control` |  | The description holds a control character: write it in plain text |
| `description_too_long` | `length`, `limit` | The description has {length} characters: use at most {limit}, a sentence or two |
| `disk_almost_full` | `free` | The disk of the server is almost full, with {free} MiB free: nothing was added. Ask its administrator to make room, or purge Windows from the trash |
| `email_already_yours` | `email` | {email} is already your e-mail address |
| `email_link_gone` |  | This link is unknown, used or expired: change your address again from your account |
| `email_taken` | `email` | {email} is already the e-mail address of another person of this Cahut |
| `every_window_too_long` |  | A skill for every Window holds a SKILL.md of 16 KiB at most, since AIs receive it whole when they publish a Window: shorten it, and move the details into its files, which it names |
| `every_window_too_many` |  | Three skills of this Cahut are for every Window, the most it may: take the mark off one of them before you give it to another |
| `file_changed` | `file` | File {file} changed since the changed_at given: look at it again with list_files |
| `file_empty` |  | This file is empty: a library takes files that hold something |
| `file_name_taken` | `name`, `room` | Name {name} is taken in the library of the Room {room}: choose another |
| `file_not_found` | `file` | No file {file}: list_files gives the names of the files of a Room |
| `file_too_large` |  | This file is too large: a file of a library holds 500 MB at most |
| `handle_invalid` | `handle` | Handle {handle}: use 2 to 32 lowercase letters, digits and hyphens, starting with a letter and ending with a letter or a digit |
| `handle_knocks_waiting` |  | Knocks wait for you: answer them before you change your handle, since they name the addresses of your personal Room |
| `handle_reserved` | `handle` | Handle {handle} is reserved: it names a page of every Cahut |
| `handle_room_cannot_move` | `room`, `name` | Your Room {room} would be named {name}, which another Room holds or which is too long: choose another handle |
| `handle_taken` | `handle` | Handle {handle} is taken, by a person or a Room |
| `invitation_author_only` | `room`, `window` | {room}/{window} opens to its author alone, so nobody else signs in to read it, and it has no Key: make a share link instead, with create_share_link, and max_openings 1 for a single reader |
| `invitation_gone` |  | This invitation does not open the Window any more: it was taken back, it expired, or the Window changed its Key or its access. Ask the person who invited you for a new one |
| `invite_address_internal` | `room`, `window` | {room}/{window} opens to the people of the Cahut only: invite people of the Cahut by handle, or set its access to key first, so that each address gets a personal link |
| `invite_address_room_only` | `room`, `window` | {room}/{window} opens to its Room only: invite people of the Cahut by handle, or set its access to key first, so that each address gets a personal link |
| `invite_bad_address` | `to` | To: {to} is not an e-mail address: give one address alone, such as jane@example.com |
| `invite_by_address` | `to` | {to}: in this Cahut, which is individual, invite by e-mail address, to a Window with a Key or public |
| `invite_disabled` | `handle` | {handle} is disabled, and cannot read the Window |
| `invite_no_person` | `to` | No person {to} in this Cahut: invite someone else by e-mail address |
| `invite_not_in_room` | `handle`, `room`, `window` | {handle} is not in the Room {room}, and {room}/{window} opens to its Room only: add them to the Room, or set its access to internal or key first |
| `key_has_spaces` |  | The Key starts or ends with a space |
| `key_too_long` | `limit` | The Key has more than {limit} characters |
| `key_too_short` | `length`, `limit` | The Key has {length} characters: give it {limit} at least, or let Cahut draw one |
| `legal_link_in_french_only` | `link`, `page` | {link}: give {page} too, the address of the page for every other language; the address in French takes its place in French only |
| `legal_link_invalid` | `link` | {link}: give the address of a page, which starts with https://, such as https://example.org/terms, or leave it out to remove the link |
| `library_full` |  | This library holds 2,000 files, the most it may, those on their way included: delete some before you add others |
| `listing_invalid` | `listing` | {listing}: give the address of the listing of this Cahut in the directory, such as https://claude.ai/directory/my-cahut, or leave it out to remove it |
| `name_empty` |  | Name is empty |
| `name_too_long` |  | Name is longer than 200 bytes |
| `no_mail` |  | This Cahut sends no e-mail: an administrator of the Cahut sets its relay first, on the page E-mail of the console |
| `no_mail_to_invite` |  | This Cahut sends no e-mail: give them the address of the Window yourself, with its Key if it has one |
| `no_password_link` |  | This Cahut sends no e-mail: an administrator of the Cahut can give you a new link |
| `not_in_room` | `room` | You are not in the Room {room}: only its members have access to it, and the owners of a team Room can add you |
| `password_too_long` | `length`, `limit` | The password has {length} characters: use at most {limit} |
| `password_too_short` | `length`, `limit` | The password has {length} characters: use at least {limit} |
| `person_disk_limit` | `person`, `used`, `added`, `limit`, `remedy`, `ask` | {person} keep {used}, and {added} more would take them past the limit of each person in this Cahut, {limit}: {remedy}, or {ask} |
| `report_decided` | `report` | Report {report} is decided already: list_reports gives those that wait |
| `report_note_too_long` | `limit` | The note holds more than {limit} characters: keep it shorter |
| `room_name_invalid` | `name` | Name {name}: use 1 to 63 lowercase letters, digits and hyphens, starting and ending with a letter or a digit |
| `room_name_reserved` | `name` | Name {name} is reserved: it names a page of every Cahut |
| `room_name_taken` | `name` | Name {name} is taken, by a Room or a person: choose another |
| `room_name_unavailable` | `name` | Name {name} is not available: choose another |
| `room_name_yours` | `name` | You already have a Room {name}: choose another name |
| `room_needs_an_owner` | `room` | The Room {room} needs an owner: make another person one first |
| `room_not_found` | `room` | No Room {room} among yours |
| `server_account_disabled` |  | This account is disabled: another administrator of the server can enable it |
| `server_activation_link_gone` |  | This activation link is unknown, used or expired: ask another administrator of the server for a new one, or run cahut admin link on the server |
| `session_ended` |  | Invalid or ended session |
| `setup_done` | `domain` | The Cahut of {domain} has people already: sign in at its console |
| `setup_link_gone` |  | This link to the first start does not work any more: it was used, it expired, or it is for another address; cahut setup, on the server, gives a new one |
| `share_link_end_past` | `ends_at`, `latest` | Ends_at {ends_at} is past, and a share link ends between now and {latest}: give an end in between, or none for 7 days |
| `share_link_ended` | `link` | Share link {link} has ended already: it opens nothing more |
| `share_link_label` | `limit` | Label: write it on one line, in {limit} characters at most |
| `share_link_openings` | `given`, `limit` | Max_openings {given}: give a number from 1 to {limit}, or none for a link that opens to any number of readers |
| `share_link_public` | `room`, `window` | {room}/{window} is public: its permanent address opens it to anyone, so share that address rather than a link |
| `share_link_too_long` | `ends_at`, `latest` | Ends_at {ends_at}: a share link lasts 30 days at most, until {latest}: give an end before it, or none for 7 days |
| `skill_admins_only` |  | Only the administrators of this Cahut write its skills: write the skill among your own, with the scope personal |
| `skill_has_scripts` | `path` | {path} is under scripts/, and a skill of a Cahut holds no scripts: some AI clients run them on the computer of each person, and a script would be code that someone changes from afar. Leave out scripts/, and say in SKILL.md what the AI should do instead |
| `skill_header_invalid` | `problem` | The header of SKILL.md {problem}: a SKILL.md opens with a line ---, then name and description on lines of their own, then a line ---, as Agent Skills have it |
| `skill_name_differs` |  | The name in the header of SKILL.md is not the name of this skill: keep its name in the header, or write a new skill under the other one |
| `skill_name_invalid` |  | The name of the skill is not valid: use 1 to 64 lowercase letters, digits and hyphens, such as charte-acme, without a hyphen at either end or two in a row |
| `skill_name_reserved` |  | The name cahut is kept for the skill of the plugin for Claude, which every AI of this Cahut reads: give your skill another name |
| `skill_not_found` |  | There is no skill of this name that you may read: find_skills lists them |
| `skill_path_conflict` | `path` | {path} clashes with another file of the skill: give each path once, whatever its case, never as both a file and a folder, and never as both written and removed |
| `skill_path_invalid` | `path` | {path} is not the path of a file of a skill: use a relative path of printable characters with / between folders, such as references/deck.md, of 255 bytes at most, with no part that starts with a dot, and not SKILL.md, which is the text of the skill |
| `skill_scope_individual` |  | This Cahut is individual, and has no skills of the Cahut: its people share the Cahut, not their work. Write the skill among your own, with the scope personal |
| `skill_too_large` |  | This skill is too large: a SKILL.md holds 64 KiB at most, each of its files 2 MiB, and a skill 100 files and 4 MiB in all |
| `skill_too_many` |  | This scope holds 50 skills, the most it may: delete one before you add another |
| `skill_zip_invalid` | `problem` | The zip {problem}: give the zip of a skill, with its SKILL.md at its root or in a single folder, as AI clients export them |
| `tag_invalid` | `tag` | Tag {tag}: use 1 to 32 letters, digits and hyphens, such as q3-review |
| `tags_too_many` | `count`, `limit` | {count} tags: give a Window {limit} at most |
| `title_empty` |  | Title is empty: give one |
| `title_too_long` |  | Title is longer than 200 bytes: shorten it |
| `too_many_attempts_from_address` |  | Too many attempts from this address: wait a minute |
| `too_many_invitations` | `sent`, `handle`, `limit` | {sent} invitations went out for {handle} in the last 24 hours, and {limit} is the most: send the rest later |
| `too_many_refused_sign_ins` | `minutes` | Too many refused sign-ins for this account: try again in {minutes} minutes |
| `too_many_share_links` | `room`, `window`, `limit` | {room}/{window} has {limit} share links that stand, the most: take one back before you make another |
| `too_many_share_links_today` | `made`, `handle`, `limit` | {made} share links were made for {handle} in the last 24 hours, and {limit} is the most: make the rest later |
| `too_many_sign_ins_at_once` |  | Too many sign-ins at once: try again in a few seconds |
| `upload_ended` |  | This upload is unknown, or it ended: start it again |
| `upload_incomplete` | `received`, `size` | {received} of {size} bytes received: send the rest, then finish again |
| `upload_larger_than_announced` | `size` | The file is larger than the {size} bytes announced: cancel this upload, then start again with its size |
| `upload_link_ended` |  | This upload link is unknown, or it no longer works: ask for a new one, which list_files gives an AI with upload_link |
| `upload_link_full` |  | This file goes beyond what an upload link takes, 200 files and 2 GB in all, those on their way included: ask for a new one, which list_files gives an AI with upload_link |
| `upload_link_no_room` |  | There is no room left for this file where the link sends it: the members of the Room can make some, from the console of the Cahut |
| `window_author_only` | `room`, `window`, `author` | Only the author of {room}/{window}, {author}, keeps it for themself |
| `window_name_invalid` | `name` | Name {name}: use 1 to 63 lowercase letters, digits and hyphens, starting and ending with a letter or a digit |
| `window_name_taken` | `name`, `room` | Name {name} is taken in the Room {room}, by a Window or one in its trash: choose another |
| `window_withdrawn` | `room`, `window`, `reason` | {room}/{window} was withdrawn by the moderators of this Cahut: {reason}. It serves nothing, and changes nothing, until they reinstate it, which only they can do: tell the person you act for, or ask the administrators of the Cahut |
| `window_withdrawn_by_host` | `room`, `window` | The administrators of the server withdrew {room}/{window}: only they change its reason or reinstate it |
| `window_without_author` | `room`, `window` | {room}/{window} has no author since the person it was published for was deleted: it opens to its Room, its Cahut, a Key or the public, and to no author alone |
| `withdrawal_reason_invalid` | `limit` | Give the reason of the withdrawal, in {limit} characters at most: the members of the Room of the Window read it |
| `wrong_current_password` |  | The current password is wrong |
| `wrong_handle_or_password` |  | Wrong handle or password |

## Operations of a Cahut

| Route | Who calls it | Session |
| --- | --- | --- |
| `POST /console/api/activate_account` | Anyone, to sign in | no |
| `POST /console/api/add_room_member` | Any person | yes |
| `POST /console/api/approve_authorization` | Any person | yes |
| `POST /console/api/approve_knock` | Any person | yes |
| `POST /console/api/call_window_query` | Anyone, to sign in | no |
| `POST /console/api/cancel_upload` | Whoever holds the upload | no |
| `POST /console/api/change_email` | Any person | yes |
| `POST /console/api/change_handle` | Any person | yes |
| `POST /console/api/change_name` | Any person | yes |
| `POST /console/api/change_password` | Any person | yes |
| `POST /console/api/change_window_data` | Any person | yes |
| `POST /console/api/check_account_deletion` | Any person | yes |
| `POST /console/api/check_handle` | Administrators of the Cahut | yes |
| `POST /console/api/confirm_email` | Anyone, to sign in | no |
| `POST /console/api/create_activation_link` | Administrators of the Cahut | yes |
| `POST /console/api/create_room` | Any person | yes |
| `POST /console/api/create_share_link` | Any person | yes |
| `POST /console/api/create_token` | Any person | yes |
| `POST /console/api/create_user` | Administrators of the Cahut | yes |
| `POST /console/api/delete_account` | Any person | yes |
| `POST /console/api/delete_file` | Any person | yes |
| `POST /console/api/delete_room` | Any person | yes |
| `POST /console/api/delete_skill` | Any person | yes |
| `POST /console/api/delete_user` | Administrators of the Cahut | yes |
| `POST /console/api/deny_authorization` | Any person | yes |
| `POST /console/api/deny_knock` | Any person | yes |
| `POST /console/api/describe_authorization` | Any person | yes |
| `POST /console/api/describe_sign_in` | Anyone, to sign in | no |
| `POST /console/api/describe_upload_link` | Whoever holds the upload link | no |
| `POST /console/api/disable_user` | Administrators of the Cahut | yes |
| `POST /console/api/disconnect_ai` | Any person | yes |
| `POST /console/api/dismiss_report` | Administrators of the Cahut | yes |
| `POST /console/api/enable_user` | Administrators of the Cahut | yes |
| `POST /console/api/export_skill` | Any person | yes |
| `POST /console/api/find_skills` | Any person | yes |
| `POST /console/api/finish_upload` | Whoever holds the upload | no |
| `POST /console/api/get_account` | Any person | yes |
| `POST /console/api/get_cahut` | Any person | yes |
| `POST /console/api/get_invitation` | Anyone, to sign in | no |
| `POST /console/api/get_knock` | Any person | yes |
| `POST /console/api/get_mail_relay` | Administrators of the Cahut | yes |
| `POST /console/api/get_room` | Any person | yes |
| `POST /console/api/get_skill` | Any person | yes |
| `POST /console/api/get_user` | Administrators of the Cahut | yes |
| `POST /console/api/get_window` | Any person | yes |
| `POST /console/api/import_skill` | Any person | yes |
| `POST /console/api/invite_to_window` | Any person | yes |
| `POST /console/api/list_connected_ais` | Any person | yes |
| `POST /console/api/list_files` | Any person | yes |
| `POST /console/api/list_invitations` | Any person | yes |
| `POST /console/api/list_knocks` | Any person | yes |
| `POST /console/api/list_logbook` | Any person | yes |
| `POST /console/api/list_public_windows` | Administrators of the Cahut | yes |
| `POST /console/api/list_reports` | Administrators of the Cahut | yes |
| `POST /console/api/list_rooms` | Any person | yes |
| `POST /console/api/list_tokens` | Any person | yes |
| `POST /console/api/list_users` | Any person | yes |
| `POST /console/api/list_windows` | Any person | yes |
| `POST /console/api/open_invitation` | Anyone, to sign in | no |
| `POST /console/api/open_share_link` | Anyone, to sign in | no |
| `POST /console/api/preview_files` | Any person | yes |
| `POST /console/api/preview_reported_window` | Administrators of the Cahut | yes |
| `POST /console/api/preview_skill_catalog` | Administrators of the Cahut | yes |
| `POST /console/api/preview_windows` | Any person | yes |
| `POST /console/api/publish_window` | Any person | yes |
| `POST /console/api/purge_window` | Any person | yes |
| `POST /console/api/query_window_data` | Any person | yes |
| `POST /console/api/reinstate_window` | Administrators of the Cahut | yes |
| `POST /console/api/remove_room_member` | Any person | yes |
| `POST /console/api/rename_file` | Any person | yes |
| `POST /console/api/rename_window` | Any person | yes |
| `POST /console/api/report_window` | Anyone, to sign in | no |
| `POST /console/api/request_password_link` | Anyone, to sign in | no |
| `POST /console/api/restore_window` | Any person | yes |
| `POST /console/api/retitle_window` | Any person | yes |
| `POST /console/api/revoke_invitation` | Any person | yes |
| `POST /console/api/revoke_share_link` | Any person | yes |
| `POST /console/api/revoke_token` | Any person | yes |
| `POST /console/api/rollback_skill` | Any person | yes |
| `POST /console/api/rollback_window` | Any person | yes |
| `POST /console/api/rollback_window_data` | Any person | yes |
| `POST /console/api/select_window_data` | Anyone, to sign in | no |
| `POST /console/api/send_test_mail` | Administrators of the Cahut | yes |
| `POST /console/api/set_account_deletion` | Administrators of the Cahut | yes |
| `POST /console/api/set_ai_reach` | Any person | yes |
| `POST /console/api/set_mail_notices` | Any person | yes |
| `POST /console/api/set_mail_relay` | Administrators of the Cahut | yes |
| `POST /console/api/set_room_home` | Any person | yes |
| `POST /console/api/set_room_member_role` | Any person | yes |
| `POST /console/api/set_user_email` | Administrators of the Cahut | yes |
| `POST /console/api/set_user_role` | Administrators of the Cahut | yes |
| `POST /console/api/set_window_access` | Any person | yes |
| `POST /console/api/sign_in` | Anyone, to sign in | no |
| `POST /console/api/sign_in_to_windows` | Any person | yes |
| `POST /console/api/sign_out` | Any person | yes |
| `POST /console/api/start_link_upload` | Whoever holds the upload link | no |
| `POST /console/api/start_upload` | Any person | yes |
| `POST /console/api/trash_window` | Any person | yes |
| `POST /console/api/update_room` | Any person | yes |
| `POST /console/api/update_window` | Any person | yes |
| `POST /console/api/withdraw_window` | Administrators of the Cahut | yes |
| `POST /console/api/write_skill` | Any person | yes |

## Operations of the server

| Route | Who calls it | Session |
| --- | --- | --- |
| `POST /server/api/activate_account` | Anyone, to sign in | no |
| `POST /server/api/add_domain` | Administrators of the server | yes |
| `POST /server/api/change_password` | Administrators of the server | yes |
| `POST /server/api/create_activation_link` | Administrators of the server | yes |
| `POST /server/api/create_admin` | Administrators of the server | yes |
| `POST /server/api/create_setup_link` | Administrators of the server | yes |
| `POST /server/api/disable_admin` | Administrators of the server | yes |
| `POST /server/api/enable_admin` | Administrators of the server | yes |
| `POST /server/api/get_setup` | Anyone, to sign in | no |
| `POST /server/api/get_updates` | Administrators of the server | yes |
| `POST /server/api/list_admins` | Administrators of the server | yes |
| `POST /server/api/list_domains` | Administrators of the server | yes |
| `POST /server/api/list_logbook` | Administrators of the server | yes |
| `POST /server/api/rename_admin` | Administrators of the server | yes |
| `POST /server/api/rename_domain` | Administrators of the server | yes |
| `POST /server/api/request_update` | Administrators of the server | yes |
| `POST /server/api/set_up` | Anyone, to sign in | no |
| `POST /server/api/sign_in` | Anyone, to sign in | no |
| `POST /server/api/sign_out` | Administrators of the server | yes |

## Operations that serve the server in a Cahut

The administrators of the server call these operations in every Cahut of the server, from the domain where they signed in: the Cahut is the one that the route names.

| Route | Who calls it | Session |
| --- | --- | --- |
| `POST /server/api/cahuts/<domain>/create_service_token` | Administrators of the server | yes |
| `POST /server/api/cahuts/<domain>/dismiss_report` | Administrators of the server | yes |
| `POST /server/api/cahuts/<domain>/get_cahut` | Administrators of the server | yes |
| `POST /server/api/cahuts/<domain>/list_public_windows` | Administrators of the server | yes |
| `POST /server/api/cahuts/<domain>/list_reports` | Administrators of the server | yes |
| `POST /server/api/cahuts/<domain>/list_service_tokens` | Administrators of the server | yes |
| `POST /server/api/cahuts/<domain>/preview_reported_window` | Administrators of the server | yes |
| `POST /server/api/cahuts/<domain>/reinstate_window` | Administrators of the server | yes |
| `POST /server/api/cahuts/<domain>/resume_cahut` | Administrators of the server | yes |
| `POST /server/api/cahuts/<domain>/revoke_service_token` | Administrators of the server | yes |
| `POST /server/api/cahuts/<domain>/set_cahut_settings` | Administrators of the server | yes |
| `POST /server/api/cahuts/<domain>/set_legal_links` | Administrators of the server | yes |
| `POST /server/api/cahuts/<domain>/set_listings` | Administrators of the server | yes |
| `POST /server/api/cahuts/<domain>/set_moderation_address` | Administrators of the server | yes |
| `POST /server/api/cahuts/<domain>/suspend_cahut` | Administrators of the server | yes |
| `POST /server/api/cahuts/<domain>/withdraw_window` | Administrators of the server | yes |

## Admin API

A program on the server, such as a site where people sign up, manages the people of a Cahut through the admin API, with a service token, and without a Knock. The API is off unless `cahut serve --admin-api <address>`, or `CAHUT_ADMIN_API`, gives it an address of the machine itself, such as `127.0.0.1:8090`: Cahut refuses to start with another one, and the API refuses every client that is not on the machine.

| Route | What it runs |
| --- | --- |
| `POST /api/<operation>` | An operation of the Cahut that the host of the request names, among those open to services |

Calls, inputs, outputs and errors are those of the API of the console, with a service token in the header `Authorization: Bearer <token>` in place of a session. A service token starts with `cahut_svc_`. It belongs to one Cahut, and opens nothing else: neither the console, nor MCP, nor the Windows. The administrators of the server create one with `cahut service-token create`, see them with `cahut service-token list` and revoke one with `cahut service-token revoke`, which ends its access at once.

```bash
curl -X POST http://127.0.0.1:8090/api/check_handle \
  -H "Host: cahut.example.com" -H "Authorization: Bearer <service token>" -d '{"handle": "ada"}'
```

| Route | What it does |
| --- | --- |
| `POST /api/check_handle` | Say whether a handle can go to a new person: of the form of a handle, not reserved, and held by no person and by no Room. For the administrators of the Cahut. |
| `POST /api/create_activation_link` | Give a person a new single-use link, valid 7 days, where they choose their password, for instance after they forgot it. It goes to their e-mail address too, when they have one and the Cahut sends e-mail. Their password works until they use the link. |
| `POST /api/create_user` | Create a person, with their personal Room, and the link where they choose their password, which goes to their e-mail address when you give one and the Cahut sends e-mail. |
| `POST /api/disable_user` | Disable a person: their sessions end, and neither they nor their AIs can act until a person enables them again. Their Rooms and Windows stay. |
| `POST /api/enable_user` | Enable a disabled person again: they can sign in, and their AIs can act with their tokens. |
| `POST /api/get_cahut` | Describe this Cahut: its domain, the address where its Rooms and Windows open, that of its MCP endpoint, whether it sends e-mail, the links to its legal pages and its listings in the directories of AI clients, its kind, collaborative or individual, and its limits with what it holds: a call that would cross a limit is refused. |
| `POST /api/get_user` | Describe one person of the Cahut, as list_users does, with their e-mail address. For the administrators of the Cahut. |
| `POST /api/set_user_email` | Give a person an e-mail address, where their activation links and notices go, or remove it with an empty address. Their old address gets a notice. For the administrators of the Cahut. |
