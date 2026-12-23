-- Subtitles and lyrics: files people add, files found elsewhere, how far they
-- are moved in time, and translations. Songs and videos are named by root and
-- rel, so all of this outlives a drive that is away for a while.

-- A file somebody added, as it came; charset is the encoding they chose ('': found out).
CREATE TABLE subtitle_added(id INTEGER PRIMARY KEY, root TEXT NOT NULL, rel TEXT NOT NULL,
  name TEXT NOT NULL, format TEXT NOT NULL, charset TEXT NOT NULL DEFAULT '', body BLOB NOT NULL,
  user_id INTEGER NOT NULL, at INTEGER NOT NULL);
CREATE INDEX subtitle_added_file ON subtitle_added(root, rel);

-- A file elsewhere on the drives that belongs to a song or video, or (use=0) does not.
CREATE TABLE subtitle_links(root TEXT NOT NULL, rel TEXT NOT NULL, from_root TEXT NOT NULL, from_rel TEXT NOT NULL,
  use INTEGER NOT NULL, user_id INTEGER NOT NULL, at INTEGER NOT NULL,
  PRIMARY KEY(root, rel, from_root, from_rel)) WITHOUT ROWID;

-- How much later (ms) a user wants one track to come.
CREATE TABLE subtitle_offsets(user_id INTEGER NOT NULL, root TEXT NOT NULL, rel TEXT NOT NULL, track TEXT NOT NULL,
  ms INTEGER NOT NULL, PRIMARY KEY(user_id, root, rel, track)) WITHOUT ROWID;

-- What is asked to be translated. track '': the best one, chosen when its turn comes.
-- version is of the file the text came from, doc of the text itself.
CREATE TABLE subtitle_tasks(id INTEGER PRIMARY KEY, root TEXT NOT NULL, rel TEXT NOT NULL, track TEXT NOT NULL, lang TEXT NOT NULL,
  state TEXT NOT NULL CHECK(state IN ('waiting','done','failed')), direct INTEGER NOT NULL DEFAULT 0,
  version TEXT NOT NULL DEFAULT '', doc TEXT NOT NULL DEFAULT '', total INTEGER NOT NULL DEFAULT 0,
  problem TEXT NOT NULL DEFAULT '', at INTEGER NOT NULL, UNIQUE(root, rel, track, lang));
CREATE INDEX subtitle_tasks_waiting ON subtitle_tasks(direct, at) WHERE state='waiting';

-- Every line that came back, so none is ever paid for twice: copies of a text
-- (WAV and MP3, another timing) share them. text '': no service would do it.
CREATE TABLE subtitle_lines(doc TEXT NOT NULL, lang TEXT NOT NULL, n INTEGER NOT NULL, text TEXT NOT NULL,
  PRIMARY KEY(doc, lang, n)) WITHOUT ROWID;
