-- Every change the app makes to files on a drive. A row is written before the
-- disk is touched ('started'), so a change cut off half way is put right at
-- the next start, and kept after it ('done') so it can be undone ('undone').
-- batch joins what one press of a button did. Paths follow later renames.
CREATE TABLE file_ops(
  id INTEGER PRIMARY KEY, batch INTEGER NOT NULL, kind TEXT NOT NULL,
  root TEXT NOT NULL, from_rel TEXT NOT NULL, to_rel TEXT NOT NULL,
  is_dir INTEGER NOT NULL, size INTEGER NOT NULL, mtime INTEGER NOT NULL,
  undoes INTEGER NOT NULL DEFAULT 0, -- the row this one takes back
  state TEXT NOT NULL, at INTEGER NOT NULL);
CREATE INDEX file_ops_batch ON file_ops(batch);
CREATE INDEX file_ops_started ON file_ops(root) WHERE state='started';
-- What is in the Delete folder of each drive, and where it came from.
CREATE TABLE trash(
  id INTEGER PRIMARY KEY, root TEXT NOT NULL, rel TEXT NOT NULL, from_rel TEXT NOT NULL,
  is_dir INTEGER NOT NULL, size INTEGER NOT NULL, files INTEGER NOT NULL, deleted_at INTEGER NOT NULL,
  purging INTEGER NOT NULL DEFAULT 0, -- being removed for good, perhaps only in part
  -- Which thing it is, so that another one of the same name is not taken for
  -- it: its number on the disk (0: none), its time, and what a folder held
  -- (-1: not known).
  dev INTEGER NOT NULL DEFAULT 0, ino INTEGER NOT NULL DEFAULT 0, mtime INTEGER NOT NULL DEFAULT 0,
  seen_files INTEGER NOT NULL DEFAULT -1, seen_bytes INTEGER NOT NULL DEFAULT -1,
  UNIQUE(root, rel));
-- What the index knew about them (sub: the path below the deleted item, ""
-- itself), so what is put back keeps its length and the day it was added.
CREATE TABLE trash_files(
  trash_id INTEGER NOT NULL REFERENCES trash(id) ON DELETE CASCADE, sub TEXT NOT NULL,
  is_dir INTEGER NOT NULL, kind TEXT NOT NULL, size INTEGER NOT NULL, mtime INTEGER NOT NULL,
  width INTEGER, height INTEGER, duration_ms INTEGER, codecs TEXT,
  has_embedded_art INTEGER NOT NULL, broken TEXT, probed_mtime INTEGER, added_at INTEGER NOT NULL,
  PRIMARY KEY(trash_id, sub));
-- The name a file or folder had before it was first renamed here.
CREATE TABLE first_names(root TEXT NOT NULL, rel TEXT NOT NULL, name TEXT NOT NULL, PRIMARY KEY(root, rel));
-- Fingerprints for finding duplicates, good for one size and time of a file.
-- quick: of its start, middle and end; full: of all of it. part and done: a
-- full one not finished yet. disk_id: the file itself, whatever its name.
CREATE TABLE file_hashes(
  root TEXT NOT NULL, rel TEXT NOT NULL, size INTEGER NOT NULL, mtime INTEGER NOT NULL,
  quick TEXT NOT NULL DEFAULT '', full TEXT NOT NULL DEFAULT '', disk_id TEXT NOT NULL DEFAULT '',
  part BLOB, done INTEGER NOT NULL DEFAULT 0, failed INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY(root, rel));
CREATE INDEX file_hashes_full ON file_hashes(full) WHERE full<>'';
-- The search for duplicates: one row, what it is doing.
CREATE TABLE dupe_run(
  id INTEGER PRIMARY KEY CHECK(id=1), run INTEGER NOT NULL, state TEXT NOT NULL,
  min_size INTEGER NOT NULL, now INTEGER NOT NULL, started_at INTEGER NOT NULL, ended_at INTEGER NOT NULL DEFAULT 0,
  stage TEXT NOT NULL DEFAULT '', files_done INTEGER NOT NULL DEFAULT 0, files_all INTEGER NOT NULL DEFAULT 0,
  bytes_done INTEGER NOT NULL DEFAULT 0, bytes_all INTEGER NOT NULL DEFAULT 0, skipped INTEGER NOT NULL DEFAULT 0);
