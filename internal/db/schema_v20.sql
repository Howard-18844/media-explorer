-- series

-- A series made by hand: folders shown as episodes, in the order given. It is
-- shared by everyone, and only points at folders: deleting one touches no file.
CREATE TABLE series(
  id INTEGER PRIMARY KEY, name TEXT NOT NULL, created_at INTEGER NOT NULL);
-- root and rel are named as elsewhere so that renaming a folder follows.
CREATE TABLE series_folders(
  series_id INTEGER NOT NULL REFERENCES series(id) ON DELETE CASCADE,
  root TEXT NOT NULL, rel TEXT NOT NULL, position INTEGER NOT NULL,
  PRIMARY KEY(series_id, root, rel));
-- "Show as series" (1) or "Show as folders" (0), where someone chose.
CREATE TABLE series_pref(
  root TEXT NOT NULL, rel TEXT NOT NULL, "on" INTEGER NOT NULL,
  PRIMARY KEY(root, rel));
