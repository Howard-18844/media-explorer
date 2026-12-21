-- Search, sorting, the tag blocklist and SFW mode.

-- What DLsite says about a work besides its tags. By code, not by folder: a
-- copy or a moved folder is the same work. age: 'all', 'r15' or 'adult', ''
-- when unknown. langs: ',ja,zh-hant,', '' when unknown.
CREATE TABLE work_facts(code TEXT PRIMARY KEY, age TEXT NOT NULL DEFAULT '', langs TEXT NOT NULL DEFAULT '');

-- Tags a user never wants to see.
CREATE TABLE blocked_tags(
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL COLLATE NOCASE,
  PRIMARY KEY(user_id, name));

-- Searches kept under a name; search is what the page needs to open one again.
CREATE TABLE saved_searches(
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL COLLATE NOCASE, search TEXT NOT NULL,
  UNIQUE(user_id, name));

-- Finding a tag by its other name without reading every tag there is.
CREATE INDEX work_terms_alt ON work_terms(kind, alt);
-- The same index as before with the playing time in it, so the total of a
-- folder is added up without reading the files' rows.
DROP INDEX files_media;
CREATE INDEX files_media ON files(root, rel, name, duration_ms) WHERE is_dir=0 AND kind IN ('audio','video');
CREATE INDEX files_subs ON files(root, parent_rel, name) WHERE kind='subtitle';
