-- Details looked up for a folder or file (DLsite for ASMR, r18.dev for JAV).
-- Keyed by (root, rel) like tags. state: 'ok' found, 'none' looked up without
-- a confident match (tried again later). manual: the code was typed in, so
-- the automatic lookup leaves the row alone.
CREATE TABLE works(
  root TEXT NOT NULL, rel TEXT NOT NULL,
  state TEXT NOT NULL, source TEXT NOT NULL DEFAULT '', code TEXT NOT NULL DEFAULT '',
  title TEXT NOT NULL DEFAULT '', alt_title TEXT NOT NULL DEFAULT '',
  released TEXT NOT NULL DEFAULT '', rating REAL NOT NULL DEFAULT 0,
  manual INTEGER NOT NULL DEFAULT 0, checked_at INTEGER NOT NULL,
  search TEXT NOT NULL DEFAULT '', -- everything searchable, lower case
  PRIMARY KEY(root, rel));
CREATE INDEX works_code ON works(code) WHERE state='ok';
-- kind: tag, actor (voice actor or actress), maker (circle or studio), series.
-- alt is the name in the other language.
CREATE TABLE work_terms(
  root TEXT NOT NULL, rel TEXT NOT NULL, kind TEXT NOT NULL,
  name TEXT NOT NULL COLLATE NOCASE, alt TEXT NOT NULL DEFAULT '' COLLATE NOCASE,
  pos INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY(root, rel, kind, name),
  FOREIGN KEY(root, rel) REFERENCES works(root, rel) ON DELETE CASCADE);
CREATE INDEX work_terms_name ON work_terms(kind, name);
