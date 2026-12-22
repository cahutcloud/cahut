---
title: Files
description: Each Room keeps the photos, videos, PDFs and other files that its people send, and their AIs place them in Windows by their names. How to send files, what Cahut erases from them, who sees them, and their limits.
---

Each Room, personal Rooms included, has a library: the photos, videos, PDFs and other files that its people send. Their AIs place them in Windows. An AI sees a photo that you attach to a conversation, but it does not hold the file: send it to the library.

## In one minute

**On a phone**, or in any conversation with your AI:

1. Ask an AI that is [connected to your Cahut](/connect/ai-clients/): "Make a site with the photos of our open day."
2. It gives you a link. Open it on the device that holds your photos, and choose them. It asks for no account.
3. Keep that page open until it says that your files are received. Then go back to the conversation, and say that it is done.

**On a computer**, from the console:

1. Open the Room in [the console](/admin/console/), then its tab **Files**.
2. Drop your files on the page, paste them, or choose them.
3. Once they are all sent, ask your AI: "Make a site with the photos I just sent to marketing."

## Send files

### From the console

- When the connection breaks, each file goes on where it stopped once it is back. The screen stays on while files go, when the browser can keep it so.
- You may open another screen of the console meanwhile. Closing the page cancels the files still on their way. If your session ends, sign in again there: the console names the files that were not sent.
- Photos are made smaller: a JPEG of more than 2,560 pixels on its long side is reduced to that. A PNG, a video and any other file keep their size.
- **Keep the originals** sends each file as it is: nothing is reduced, and [nothing is erased](#what-cahut-erases).

### From a conversation

The link that your AI gives opens a page of your Cahut, on any device. Files go from there as from the console.

- It lasts an hour, and takes 200 files and 2 GB. A file on its way when the hour ends still arrives.
- Whoever holds it adds files to the Room in your name, and [does nothing else](#who-sees-what). The company that runs your AI holds it too, since the AI wrote it.
- It stops when you disconnect the AI or revoke its token, when the AI may no longer write in the Room, when you leave the Room, and when your account is disabled. You cannot take it back by itself.
- An AI that may only read gets no link. Send your files from the console.

### From a terminal

An AI with a terminal, such as Claude Code, sends the files of your computer itself, one at a time, at an address that comes with the link:

```bash
curl -T team.jpg https://cahut.example.com/-/upload/<link>/
```

Keep the final slash: `curl` adds the name. For a name with square brackets, add `-g`.

Cahut erases where these photos were taken too, but only the browser makes them smaller. A transfer that breaks starts again from the beginning: for a large video on a slow connection, use the page.

## Who sees what

| Who | What they get |
| --- | --- |
| The people of the Room | Its files, which they open, send, rename, replace and delete |
| Their AIs, in the Rooms that they reach | [What the list says of each file, and small previews](#what-goes-to-the-company-that-runs-your-ai) |
| The readers of a Window | The files placed in that Window, and nothing else of the library |
| Whoever holds an [upload link](#from-a-conversation) | The names of the Room, of the Cahut and of the AI. They add files, and read none |
| The administrators of the Cahut | No file, unless they are in the Room. They and their AIs read the whole [Logbook](/concepts/knock-first-and-logbook/#the-logbook), which names each file sent |

The console opens a file at an address of its own, which works for 4 hours at most, while you stay signed in and in the Room. Until then, whoever you give it to opens the file without signing in. To share a file, place it in a Window.

## What a library holds

Any type of file, in one list without folders, the latest first. AIs and Windows name a file by its Room and its name, as in `marketing/team.jpg`. A name is unique in its Room, whatever its case: a file whose name is taken becomes `team-2.jpg`, and sending never replaces a file.

## What goes to the company that runs your AI

What your AI reads goes to the company that runs it:

- **The list of the files of a Room**: their names, types, sizes, dimensions, lengths and dates, what Cahut says of them, and the Windows that show them.
- **Small previews** of the photos and videos that it asks for by their names, of 640 pixels at most on their long side. It needs them to choose the photo that opens a page, or to write a caption.
- **A few words of an HTML page** of the library, once a Window shows it, when a search finds them.
- **The names and sizes of the files sent**, in the Logbook. The AI of an administrator of the Cahut reads those of every Room, personal Rooms included. An AI granted a few Rooms reads the Logbook of those alone.

Cahut never gives an AI the file itself, nor what a PDF says. To keep the files of a Room from an AI, do not grant it that Room: see [Connected AIs](/connect/ai-clients/#connected-ais).

## What Cahut erases

Phones and cameras write in each photo and video where it was taken. Cahut erases it from the JPEG, PNG, WebP and GIF images and the MP4 and MOV videos that it receives, whatever their name says.

| File | What goes | What stays |
| --- | --- | --- |
| A photo | The place, titles, captions, keywords, comments, the notes of the maker of the camera, the small image kept inside the file, the video of a motion photo, and every text of a PNG | The image, its colors and its orientation, the date, the camera, its lens and settings, the software, the author and their rights |
| A photo made smaller by your browser, or turned into a JPEG | All that the file says | The image, upright |
| A GIF | Its comments, its texts, and what applications wrote in it | The images, their colors, and how they follow one another |
| A video | The place, its titles, its cover, its subtitles, what a camera writes among the pictures, and the other tracks, such as the GPS track of an action camera | The picture, the sound, the timecode and the date |

- To show subtitles, keep the original of the video, or give the page a `.vtt` file.
- Cahut cannot clean some files, or not whole, such as photos in HEIC, TIFF, AVIF or a raw format, videos in WebM, MKV or AVI, and a file that is damaged. It tells you, and your AI: "It may still say where it was taken." It says so too of the photos and videos that you keep as originals.
- Any other file stays as it is, such as a sound recording or a PDF, with all that it says: its author, or the place of a recording. Cahut does not mark it.
- Cameras differ, and one may write the place where Cahut does not look. When a place must stay private, check the file yourself before you send it, and what it shows: a street sign stays.

## Files that some browsers do not show

| File | What happens |
| --- | --- |
| HEIC, the photos of many iPhones | A browser that reads them, such as Safari, turns them into JPEG before it sends them. Otherwise, Cahut keeps the file, and says to send a JPEG |
| HEVC, the videos of many recent phones | Cahut converts no video: it keeps the file, and says that many browsers do not play it. On an iPhone, choose **Most Compatible** in Settings, Camera, Formats, before you film |
| PDF | The page links to it, and it opens in a new tab. In a frame of the page, it may not show |

## Files in a Window

Your AI places a file with `from_file`: see [The files of the user](/connect/publish/#the-files-of-the-user). The file then opens to whoever [opens the Window](/concepts/access/). In a public Window, it is public at once, without a Knock. A file of a personal Room may go in a Window of a team, when the AI reaches both Rooms.

## Rename, replace and delete

Any member of the Room does it, in the panel of the file. AIs do not. A published page never changes by itself:

- **Rename.** The Windows that show the file keep it. AIs find it under its new name.
- **Replace.** Another file takes its place, under the same name. The Windows keep the former one, and the console offers to update those that you may change. Each gets a new version, which goes back like any other.
- **Delete.** The file leaves the library for good: there is no trash. The Windows that show it keep it, until an update takes it out.

Deleting a Room deletes its library. When a person leaves a team Room, or is deleted, the files that they sent there stay. The team Rooms that a deleted person alone owned go with them, files included.

## Limits

| What | At most |
| --- | --- |
| A file | 500 MB, which is 500 million bytes |
| Files in a library | 2,000, those on their way included |
| An upload that is not finished | Kept for 24 hours, or until another upload of the same person needs its place, once it has been silent for 10 minutes |
| Previews that an AI asks for in one call | 10 files of one Room, 700 kB in all |

- The files of a library count in the [disk of the Cahut](/concepts/cahuts/#limits), and not in the 32 MiB of a Window. Deleting a file that a Window still shows frees nothing.
- A file is refused when it would cross a limit, or leave less than 1 GiB free on the server.
- A photo of more than 50 megapixels has no preview, nor have some large ones below, such as a progressive JPEG of 40, nor a HEIC photo. The preview of a video comes from your browser: a video sent with `curl` has none. These files go in a Window like the others.

[ADR 67](https://github.com/cahutcloud/cahut/blob/main/docs/adr/0067-a-library-of-files-in-each-room.md) says why the library works this way.
