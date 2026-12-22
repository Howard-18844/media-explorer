-- covers and PV
-- The cover chosen for a folder. source: 'file' is a file of the index, in the
-- folder or anywhere else (src_root, src_rel); 'app' is a picture kept in the
-- app's own data (name). below: the folders inside get it too.
CREATE TABLE folder_covers(root TEXT NOT NULL, rel TEXT NOT NULL, source TEXT NOT NULL,
  src_root TEXT NOT NULL DEFAULT '', src_rel TEXT NOT NULL DEFAULT '', name TEXT NOT NULL DEFAULT '',
  below INTEGER NOT NULL DEFAULT 0, at INTEGER NOT NULL, PRIMARY KEY(root, rel)) WITHOUT ROWID;
-- Which part of a folder's cover, and of its backdrop, shows where they are
-- cut: percent from the left and from the top.
CREATE TABLE cover_positions(root TEXT NOT NULL, rel TEXT NOT NULL, what TEXT NOT NULL CHECK(what IN ('cover','backdrop')),
  x INTEGER NOT NULL, y INTEGER NOT NULL, PRIMARY KEY(root, rel, what)) WITHOUT ROWID;
-- Files put into a folder to be its cover: a clip among them is not a track.
CREATE TABLE cover_files(root TEXT NOT NULL, rel TEXT NOT NULL, PRIMARY KEY(root, rel)) WITHOUT ROWID;
-- The PV chosen for a folder. choice: 'file' (src_root, src_rel), 'sample'
-- (the video DLsite has) or 'none'. No row: found by its name.
CREATE TABLE folder_pv(root TEXT NOT NULL, rel TEXT NOT NULL, choice TEXT NOT NULL,
  src_root TEXT NOT NULL DEFAULT '', src_rel TEXT NOT NULL DEFAULT '', PRIMARY KEY(root, rel)) WITHOUT ROWID;
-- DLsite's pictures and sample videos of a work (JSON lists, NULL: not asked
-- yet), and the one kept as the cover of its folders that have none. By code:
-- several folders may hold the same work. tried_at: ms, of a cover not found.
CREATE TABLE work_media(code TEXT PRIMARY KEY, pictures TEXT, videos TEXT,
  cover TEXT NOT NULL DEFAULT '', tried_at INTEGER NOT NULL DEFAULT 0) WITHOUT ROWID;
