-- streaming
-- Where the pictures of a video can be decoded from by themselves, read once per file version.
-- points: the times in ms from the start of the file, each as a varint added to the one before;
-- NULL when they could not be read. indexed: the file has a list of its own, so a player can jump.
CREATE TABLE jump_points(
  root TEXT NOT NULL, rel TEXT NOT NULL,
  size INTEGER NOT NULL, mtime INTEGER NOT NULL,
  points BLOB, indexed INTEGER NOT NULL, at INTEGER NOT NULL,
  PRIMARY KEY(root, rel));

-- Copies of videos with sound every player can decode and a list of jump points.
-- name is the file in the data folder; '' when no copy could be made of this version.
CREATE TABLE helper_copies(
  root TEXT NOT NULL, rel TEXT NOT NULL,
  size INTEGER NOT NULL, mtime INTEGER NOT NULL,
  name TEXT NOT NULL, bytes INTEGER NOT NULL DEFAULT 0,
  made_at INTEGER NOT NULL, used_at INTEGER NOT NULL,
  PRIMARY KEY(root, rel));

-- When a file's work was last opened, by anybody: what is likely to be played soon.
CREATE TABLE opened_files(
  root TEXT NOT NULL, rel TEXT NOT NULL, at INTEGER NOT NULL,
  PRIMARY KEY(root, rel));
CREATE INDEX opened_files_at ON opened_files(at);

-- Settings of the whole server, not of one user.
CREATE TABLE stream_settings(key TEXT PRIMARY KEY, value TEXT NOT NULL);
