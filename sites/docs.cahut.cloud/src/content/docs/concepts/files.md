---
title: Files
description: Each Room keeps the photos, videos, PDFs and other files that its people send, and their AIs place them in Windows by their names. How to send files, what Cahut erases from them, who sees them, and their limits.
---

Each Room has a library: the photos, videos, PDFs and other files that its people send to it. Their AIs place them in Windows by their names, such as `marketing/team.jpg`. A file goes from your browser to your Cahut. The AI gets its name and, when it asks, a small preview. See [ADR 67](https://github.com/cahutcloud/cahut/blob/main/docs/adr/0067-a-library-of-files-in-each-room.md).

An AI sees a photo that you attach to a conversation, but it does not hold the file, and cannot pass it on. The library is where it finds your files.

## What a library holds

- Any type of file. It is one list, without folders, the latest file first.
- Each Room has its own, personal Rooms included.
- AIs and Windows name a file by its Room and its name, as in `marketing/team.jpg`. A name is unique in its Room, whatever its case. When you send a file whose name is taken, it becomes `team-2.jpg`: sending never replaces a file.

## Who sees what

| Who | What they get |
| --- | --- |
| The people of the Room | Its files, which they open, send, rename, replace and delete in the console |
| Their AIs, in the Rooms that they reach | The name, type, size and dimensions of each file, the Windows that show it, and [small previews](#what-goes-to-the-company-that-runs-your-ai) of the photos and videos that they ask for |
| The readers of a Window | The files placed in that Window, and nothing else of the library |
| Whoever holds an [upload link](#from-a-conversation) | The names of the Room, of the Cahut and of the AI that asks. They add files to the Room, and read none |
| The administrators of the Cahut | No file, unless they are in the Room. They read the whole Logbook, which names each file sent |

The console opens a file at an address of its own, which works for 4 hours at most, while you stay signed in and in the Room. Until then, whoever you give that address to opens the file without signing in. To share a file, place it in a Window.

## Send files

### From the console

Open a Room in [the console](/admin/console/), then its tab **Files**. Drop your files on the page, paste them, or choose them. A folder that you drop gives the files it holds.

- The files go three at a time. When the connection breaks, each goes on where it stopped once it is back.
- You may open another screen of the console meanwhile. Closing the page cancels the files that are still on their way, and the browser asks first. If your session ends meanwhile, sign in again in the same page: it names the files that were not sent.
- Photos are made smaller. A JPEG of more than 2,560 pixels on its long side is reduced to that, which is enough for a page. A PNG, a video and any other file keep their size.
- **Keep the originals** sends each file as it is. Nothing is reduced, and [nothing is erased](#what-cahut-erases).

The screen shows the files as tiles. Search them by name, or show only the photos, the videos, the PDFs or the others. A file opens in a panel, with the Windows that show it.

### From a conversation

Ask your AI for a page with your files:

```text
Make a site with the photos of our open day, and publish it in marketing.
```

It calls [`list_files`](/reference/mcp-tools/#list_files) with `upload_link`, and gives you the link of a page of your Cahut. Open it on any device, such as the phone that holds the photos: it asks for no account. Send your files there, as on the **Files** screen, then go back to your conversation and say it is done. The AI finds them in the Room and places them.

- The link lasts an hour, and takes 200 files and 2 GB. A file on its way when the hour ends still arrives.
- Whoever holds it adds files to the Room in your name. They read no file there, and delete nothing. The page tells them the name of the Room, which is yours for your personal Room. The company that runs your AI holds the link too, since the AI wrote it.
- The link cannot be taken back by itself. It stops when you disconnect the AI or revoke its token, when the AI may no longer write in the Room, when you leave the Room, and when an administrator disables your account.
- An AI that may only read gets no link. Send your files from the console.

The files stay in the library once the link has ended.

### From a terminal

An AI with a terminal, such as Claude Code, sends the files of your computer itself. With the link comes an address for `curl -T`, one file at a time:

```bash
curl -T team.jpg https://cahut.example.com/-/upload/<link>/team.jpg
```

```text
"team.jpg" received, 1.2 MB. Place it with from_file "marketing/team.jpg".
```

The answer says when the file may still say where it was taken. When its name holds a quotation mark, the answer gives the name to place alone, on the next line.

A photo sent this way is not made smaller, but Cahut erases where it was taken. A transfer that breaks keeps nothing, and starts again from the beginning: for a large video on a slow connection, use the page.

## What Cahut erases

Phones and cameras write in each photo and video where it was taken. Cahut erases it from what it receives, from the console, from a link or from `curl`: from JPEG, PNG, WebP and GIF images, and from MP4 and MOV videos. It knows them by their content, whatever their name says.

| File | What goes | What stays |
| --- | --- | --- |
| A photo | The place, titles, captions, keywords and comments, the notes of the maker of the camera, the small image kept inside the file, and what follows the image, such as the video of a motion photo | The image, its colors and its orientation, the date, the camera and its settings, the author and their rights |
| A photo made smaller by your browser, or turned into a JPEG | All of that, and the date, the camera and the author too | The image, upright |
| A PNG | The same as for a photo, and every text that it holds | The image, and what stays in a photo |
| A GIF | Its comments, its texts, and what applications wrote in it | The images, their colors, and how they follow one another |
| A video | The place, its titles and its cover, what a camera writes among the pictures, such as its position, and every track but the picture, the sound and the timecode, such as the GPS track of an action camera or the subtitles of a drone | The picture and the sound as they were, and the date |

- **Keep the originals** erases nothing: the files keep everything, the place included. Cahut then says that a photo or a video may still say where it was taken.
- A video loses the subtitles that it holds inside. Keep the original, or give the page a `.vtt` file.
- Cahut cannot clean some files, or not whole: photos in HEIC, TIFF, AVIF or a raw format, videos in WebM, MKV or AVI, MP4 and MOV videos whose pictures are in a less common format, and a file that is damaged. It keeps them and says so: "It may still say where it was taken." You read it where you send the file and in its panel, and your AI in its list.
- Any other file stays as it is, such as a sound recording or a PDF, with all that it says: its author, or the place of a recording. Cahut does not mark it.
- Cameras differ, and one may write the place where Cahut does not look. When a place must stay private, check the file yourself before you send it.

Cahut erases what a file says, not what an image shows: a street sign stays.

## What goes to the company that runs your AI

What your AI reads of a library goes to the company that runs it:

- the names of the files, their type, their size, their dimensions, and the Windows that show them, when it lists a Room;
- small previews of photos and videos, when it asks for them by their names: images of 640 pixels at most on their long side, for 10 files of one Room at most in a call. It needs them to choose the photo that opens a page, or to write a caption that says what is there.

A list alone sends no image. Cahut never gives an AI the file itself, nor what a PDF says. Previews hold none of what the file said of the place.

To keep the files of a Room from an AI, do not grant it that Room: see [Connected AIs](/connect/ai-clients/#connected-ais).

## Files that some browsers do not show

| File | What happens |
| --- | --- |
| HEIC, the photos of many iPhones | Most browsers do not show them. A browser that reads them, such as Safari, turns them into JPEG before it sends them. Another sends them as they are, and so do `curl` and **Keep the originals**: Cahut keeps the file, and says to send a JPEG |
| HEVC, the videos of many recent phones | Many browsers do not play them. Cahut converts no video: it keeps the file, and says so. On an iPhone, choose **Most Compatible** in Settings, Camera, Formats, before you film |
| PDF | Browsers do not show one inside a Window. The page links to it, and it opens in a new tab |

## Files in a Window

A file given to `publish_window` or `update_window` names `from_file` in place of its `content`:

```json
"files": [
  { "path": "index.html", "content": "<!doctype html>..." },
  { "path": "img/team.jpg", "from_file": "marketing/team.jpg" },
  { "path": "prices.pdf", "from_file": "marketing/prices.pdf" }
]
```

- The person the AI acts for is in the Room of the file, and the AI reaches it. A file of a personal Room may go in a Window of a team.
- The file becomes a file of that version of the Window, at its address, and opens to whoever [opens the Window](/concepts/access/). In a public Window, it is public at once, without a Knock. `rollback_window` goes back to the version without it.
- An update keeps the files that it does not name, as it keeps the others. `edits` do not change them.
- `get_window` marks each with `library`, and gives its size and its type, never its content. It gives its name in the library to those who read that library only, with `outdated` when another file has replaced it there.

A page links to a PDF in a new tab:

```html
<a href="prices.pdf" target="_blank">Our prices (PDF)</a>
```

In a frame, or behind a link without `target="_blank"`, the reader may see an empty page.

## Rename, replace and delete

Any member of the Room does it, in the panel of the file. AIs do not: they place files, and never change a library, except by the files that their link brings.

A published page never changes by itself:

- **Rename.** The Windows that show the file keep it. AIs find it under its new name.
- **Replace.** Another file takes its place, under the same name. The Windows that show the former one keep it, and the console offers to update those that you may change. Each gets a new version, which goes back like any other.
- **Delete.** The file leaves the library for good: there is no trash. The Windows that show it keep it, and the console says how many there are. To take it out of a page, update the Window.

Deleting a Room deletes its library. A Window of another Room keeps the files it shows. When a person leaves a team Room, or is deleted, the files that they sent stay in it.

## Limits

| What | At most |
| --- | --- |
| A file | 500 MB |
| Files in a library | 2,000, those on their way included |
| An upload that is not finished | Kept for 24 hours |
| An upload link | 1 hour, 200 files and 2 GB |
| Previews that an AI asks for in one call | 10 files of one Room, 700 kB in all |
| Files in a Window, those of a library included | 500 |

Sizes count in units of 1000: 500 MB is 500 million bytes.

- The files of a library do not count in the 32 MiB of a Window.
- They count in the [disk of the Cahut](/concepts/cahuts/#limits), and in an individual Cahut in that of their person. A file counts once, however many Windows show it, until neither the library nor a version of a Window keeps it. Deleting a file that a Window still shows frees nothing.
- An upload counts from its start, at the size of its file. It is refused when it would cross a limit, or leave less than 1 GiB free on the server.
- A photo of more than 50 megapixels has no preview, nor has one in a format that Cahut does not clean, such as HEIC. That of a video comes from your browser: a video sent with `curl` has none. These files go in a Window like the others.

## The Logbook

The [Logbook](/concepts/knock-first-and-logbook/#the-logbook) keeps:

- each file sent, renamed, replaced or deleted, with its name and its size, the person, and the AI whose link brought it;
- each list that an AI asks for, and the names of the photos and videos that it saw in small;
- how many files of a publication come from a library, without their names, which may be those of a personal Room.

It never holds a file, nor an upload link. Administrators read the whole Logbook, and so the names of the files sent to every Room, personal ones included.
