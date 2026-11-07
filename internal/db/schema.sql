CREATE TABLE files(
  id INTEGER PRIMARY KEY, root TEXT NOT NULL, rel TEXT NOT NULL, parent_rel TEXT NOT NULL,
  name TEXT NOT NULL, is_dir INTEGER NOT NULL, kind TEXT NOT NULL,
  size INTEGER NOT NULL DEFAULT 0, mtime INTEGER NOT NULL DEFAULT 0,
  width INTEGER, height INTEGER, duration_ms INTEGER, codecs TEXT,
  has_embedded_art INTEGER NOT NULL DEFAULT 0, broken TEXT, probed_mtime INTEGER,
  UNIQUE(root, rel));
CREATE INDEX files_parent ON files(root, parent_rel);
CREATE TABLE item_folders(
  dir_id INTEGER PRIMARY KEY REFERENCES files(id) ON DELETE CASCADE,
  folder_img_id INTEGER, cover_video_id INTEGER, cover_image_id INTEGER,
  main_ids TEXT NOT NULL);
CREATE TABLE jobs(
  id INTEGER PRIMARY KEY, kind TEXT NOT NULL, target_id INTEGER NOT NULL,
  arg TEXT NOT NULL DEFAULT '', priority INTEGER NOT NULL, state TEXT NOT NULL,
  attempts INTEGER NOT NULL DEFAULT 0, error TEXT, created_at INTEGER NOT NULL);
CREATE UNIQUE INDEX jobs_pending ON jobs(kind, target_id, arg) WHERE state IN ('queued','running');
CREATE TABLE users(id INTEGER PRIMARY KEY, username TEXT UNIQUE NOT NULL,
  pass_hash TEXT NOT NULL, is_admin INTEGER NOT NULL, created_at INTEGER NOT NULL);
CREATE TABLE sessions(token_hash TEXT PRIMARY KEY, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  csrf TEXT NOT NULL, expires_at INTEGER NOT NULL);
CREATE TABLE user_settings(user_id INTEGER NOT NULL, key TEXT NOT NULL, value TEXT NOT NULL,
  PRIMARY KEY(user_id, key));
