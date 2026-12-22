-- Each Room has a library of files, which people fill and AIs place in
-- Windows. See docs/adr/0067-a-library-of-files-in-each-room.md.

-- What the files hold, each once on the disk, at library/<uid>. A file, an
-- upload or a version of a Window keeps it; without any, it goes.
CREATE TABLE library_contents (
  id          INTEGER PRIMARY KEY AUTOINCREMENT, -- never given again: signed addresses name it
  uid         TEXT NOT NULL UNIQUE,
  size        INTEGER NOT NULL,              -- as announced, until the upload ends
  type        TEXT NOT NULL,
  width       INTEGER, height INTEGER, duration_ms INTEGER,
  thumbnail   INTEGER NOT NULL DEFAULT 0 CHECK (thumbnail IN (0, 1)), -- at library/<uid>.thumb
  warning     TEXT NOT NULL DEFAULT '' CHECK (warning IN ('', 'heic', 'hevc')),
  located     INTEGER NOT NULL DEFAULT 0 CHECK (located IN (0, 1)), -- it may still say where it was taken
  created_at  TEXT NOT NULL
) STRICT;

CREATE TABLE library_files (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  room_id     INTEGER NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
  name        TEXT NOT NULL,
  name_key    TEXT NOT NULL,                 -- composed and in lowercase
  content_id  INTEGER NOT NULL REFERENCES library_contents (id),
  added_by    INTEGER REFERENCES users (id) ON DELETE SET NULL,
  client      TEXT NOT NULL DEFAULT '',      -- the AI whose link brought it
  link        TEXT NOT NULL DEFAULT '',      -- the number of that link
  changed_at  TEXT NOT NULL,
  UNIQUE (room_id, name_key)
) STRICT;
CREATE INDEX library_files_content ON library_files (content_id);

CREATE TABLE library_uploads (
  hash          BLOB PRIMARY KEY,            -- of what the sender holds
  content_id    INTEGER REFERENCES library_contents (id), -- NULL once it ended
  file_id       INTEGER REFERENCES library_files (id) ON DELETE CASCADE, -- what it became, to end again
  room_id       INTEGER NOT NULL REFERENCES rooms (id) ON DELETE CASCADE,
  user_id       INTEGER NOT NULL REFERENCES users (id) ON DELETE CASCADE,
  name          TEXT NOT NULL,
  replaces      INTEGER REFERENCES library_files (id) ON DELETE CASCADE,
  originals     INTEGER NOT NULL CHECK (originals IN (0, 1)),
  token_id      INTEGER, connection_id INTEGER, client TEXT NOT NULL DEFAULT '',
  link          TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL
) STRICT;
CREATE INDEX library_uploads_content ON library_uploads (content_id);
CREATE INDEX library_uploads_file ON library_uploads (file_id);
CREATE INDEX library_uploads_replaces ON library_uploads (replaces);

-- The files of the library that a version of a Window shows.
CREATE TABLE window_files (
  window_id   INTEGER NOT NULL,
  number      INTEGER NOT NULL,
  path        TEXT NOT NULL,
  content_id  INTEGER NOT NULL REFERENCES library_contents (id),
  file_id     INTEGER REFERENCES library_files (id) ON DELETE SET NULL,
  PRIMARY KEY (window_id, number, path),
  FOREIGN KEY (window_id, number) REFERENCES window_versions (window_id, number) ON DELETE CASCADE
) STRICT;
CREATE INDEX window_files_content ON window_files (content_id);
CREATE INDEX window_files_file ON window_files (file_id);
