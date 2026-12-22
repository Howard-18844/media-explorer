-- Search, sorting, the tag blocklist and SFW mode.

-- The languages of a work, by code: ',ja,zh-hant,', '' when unknown.
ALTER TABLE work_facts ADD COLUMN langs TEXT NOT NULL DEFAULT '';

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
-- files_lengths has everything this one has, and the playing time.
DROP INDEX files_media;
CREATE INDEX files_subs ON files(root, parent_rel, name) WHERE kind='subtitle';
