-- Two-step login (internal/auth/otp.go). otp_last is the last time step a code
-- was used for, so none works twice. otp_codes are one-time spare codes, hashed.
ALTER TABLE users ADD COLUMN otp_secret TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN otp_on INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN otp_last INTEGER NOT NULL DEFAULT 0;
CREATE TABLE otp_codes(user_id INTEGER NOT NULL, hash TEXT NOT NULL, PRIMARY KEY(user_id, hash)) WITHOUT ROWID;

-- Moments in songs and videos, with a note.
CREATE TABLE bookmarks(id INTEGER PRIMARY KEY, user_id INTEGER NOT NULL, root TEXT NOT NULL, rel TEXT NOT NULL,
  at_ms INTEGER NOT NULL, note TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL);
CREATE INDEX bookmarks_file ON bookmarks(user_id, root, rel, at_ms);

-- How long each file was played on each day (YYYY-MM-DD, the server's time).
CREATE TABLE listened(user_id INTEGER NOT NULL, day TEXT NOT NULL, root TEXT NOT NULL, rel TEXT NOT NULL,
  ms INTEGER NOT NULL, PRIMARY KEY(user_id, day, root, rel)) WITHOUT ROWID;

-- A playlist with a rule (JSON) fills itself and has no playlist_items.
ALTER TABLE playlists ADD COLUMN rule TEXT NOT NULL DEFAULT '';

-- People and circles whose new works a user wants to hear of ('actor', 'maker'),
-- and the works DLsite listed for them; asks says when each was last asked about.
CREATE TABLE follows(user_id INTEGER NOT NULL, kind TEXT NOT NULL, name TEXT NOT NULL, added_at INTEGER NOT NULL,
  PRIMARY KEY(user_id, kind, name)) WITHOUT ROWID;
CREATE TABLE releases(code TEXT PRIMARY KEY, title TEXT NOT NULL, circle TEXT NOT NULL DEFAULT '',
  released TEXT NOT NULL DEFAULT '', cover TEXT NOT NULL DEFAULT '', found_at INTEGER NOT NULL) WITHOUT ROWID;
CREATE TABLE release_of(kind TEXT NOT NULL, name TEXT NOT NULL, code TEXT NOT NULL REFERENCES releases(code) ON DELETE CASCADE,
  PRIMARY KEY(kind, name, code)) WITHOUT ROWID;
CREATE TABLE release_asks(kind TEXT NOT NULL, name TEXT NOT NULL, at INTEGER NOT NULL, PRIMARY KEY(kind, name)) WITHOUT ROWID;

-- The words of subtitles, for searching in them. cue_fts holds them folded
-- (internal/fold) under the id of the cue. version is of the file they are from.
CREATE TABLE sub_texts(id INTEGER PRIMARY KEY, root TEXT NOT NULL, rel TEXT NOT NULL, track TEXT NOT NULL,
  version TEXT NOT NULL, at INTEGER NOT NULL, UNIQUE(root, rel, track));
CREATE TABLE sub_cues(id INTEGER PRIMARY KEY, text_id INTEGER NOT NULL REFERENCES sub_texts(id) ON DELETE CASCADE,
  start_ms INTEGER NOT NULL, end_ms INTEGER NOT NULL, text TEXT NOT NULL);
CREATE INDEX sub_cues_text ON sub_cues(text_id, start_ms);
CREATE VIRTUAL TABLE cue_fts USING fts5(text, content='', contentless_delete=1, tokenize='trigram');
CREATE TRIGGER sub_cues_gone AFTER DELETE ON sub_cues BEGIN DELETE FROM cue_fts WHERE rowid=old.id; END;
