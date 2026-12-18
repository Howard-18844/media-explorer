-- Settings of the whole server that only an admin changes (the proxy, the
-- keys of outside services), one JSON value per key.
CREATE TABLE app_settings(key TEXT PRIMARY KEY, value TEXT NOT NULL);
-- Requests sent to each outside service per period ("2026-12-19" or
-- "2026-12", Pacific time like Google's own counters). Counted before a
-- request goes out, so none goes past a free allowance.
CREATE TABLE service_usage(service TEXT NOT NULL, period TEXT NOT NULL, count INTEGER NOT NULL,
  PRIMARY KEY(service, period));
-- What a service made of a picture (by the hash of its bytes), so no picture
-- is sent to the same service twice.
CREATE TABLE cover_reads(hash TEXT NOT NULL, service TEXT NOT NULL, answer TEXT NOT NULL, at INTEGER NOT NULL,
  PRIMARY KEY(hash, service));
-- Works a folder may be, for the user to pick from, when no lookup was sure.
CREATE TABLE work_guesses(root TEXT NOT NULL, rel TEXT NOT NULL, list TEXT NOT NULL, at INTEGER NOT NULL,
  PRIMARY KEY(root, rel));
-- Translations of names: each name is sent once per language.
CREATE TABLE translations(source TEXT NOT NULL, lang TEXT NOT NULL, text TEXT NOT NULL, at INTEGER NOT NULL,
  PRIMARY KEY(source, lang));
-- The titles of a DLsite work's traditional and simplified Chinese editions;
-- cover_tried: when its picture was last used to look it up (ms).
ALTER TABLE works ADD COLUMN title_zht TEXT NOT NULL DEFAULT '';
ALTER TABLE works ADD COLUMN title_zhs TEXT NOT NULL DEFAULT '';
ALTER TABLE works ADD COLUMN cover_tried INTEGER NOT NULL DEFAULT 0;
