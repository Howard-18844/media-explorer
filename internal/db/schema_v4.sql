-- Watch progress and tags are keyed by (root, rel), not file id, so they
-- survive a file being re-indexed.
CREATE TABLE watch_progress(
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  root TEXT NOT NULL, rel TEXT NOT NULL,
  position_ms INTEGER NOT NULL, duration_ms INTEGER NOT NULL DEFAULT 0,
  updated_at INTEGER NOT NULL,
  PRIMARY KEY(user_id, root, rel));
CREATE INDEX watch_progress_recent ON watch_progress(user_id, updated_at);

CREATE TABLE tags(id INTEGER PRIMARY KEY, name TEXT NOT NULL COLLATE NOCASE UNIQUE);
CREATE TABLE file_tags(
  root TEXT NOT NULL, rel TEXT NOT NULL,
  tag_id INTEGER NOT NULL REFERENCES tags(id) ON DELETE CASCADE,
  PRIMARY KEY(root, rel, tag_id));
CREATE INDEX file_tags_tag ON file_tags(tag_id);

-- Name search. The trigram tokenizer matches any substring of 3+ characters,
-- which also works for Chinese and Japanese names (no word breaks).
CREATE VIRTUAL TABLE files_fts USING fts5(name, tokenize='trigram');
INSERT INTO files_fts(rowid, name) SELECT id, name FROM files;
CREATE TRIGGER files_fts_ins AFTER INSERT ON files BEGIN
  INSERT INTO files_fts(rowid, name) VALUES(new.id, new.name);
END;
-- The scanner's upsert sets name on every rescan; only a real change costs.
CREATE TRIGGER files_fts_upd AFTER UPDATE OF name ON files WHEN old.name IS NOT new.name BEGIN
  UPDATE files_fts SET name = new.name WHERE rowid = new.id;
END;
CREATE TRIGGER files_fts_del AFTER DELETE ON files BEGIN
  DELETE FROM files_fts WHERE rowid = old.id;
END;
