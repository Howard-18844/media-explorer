-- Watched files and favourites, per user. Keyed by (root, rel) like
-- watch_progress, so they survive a file being re-indexed.
CREATE TABLE watched(
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  root TEXT NOT NULL, rel TEXT NOT NULL,
  watched_at INTEGER NOT NULL,
  PRIMARY KEY(user_id, root, rel));
CREATE TABLE favorites(
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  root TEXT NOT NULL, rel TEXT NOT NULL,
  added_at INTEGER NOT NULL,
  PRIMARY KEY(user_id, root, rel));
-- Audio and video files in path order, for counting what is below a folder.
CREATE INDEX files_media ON files(root, rel, name) WHERE is_dir=0 AND kind IN ('audio','video');
-- The few files that are cover art, for finding the cover near a file without
-- reading every file of the folders above it.
CREATE INDEX files_covers ON files(root, parent_rel)
  WHERE is_dir=0 AND (substr(lower(name),1,6)='cover.' OR substr(lower(name),1,7)='folder.');
