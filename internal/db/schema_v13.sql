-- work pages
-- What DLsite says about a work besides its details, by code, since several
-- folders may hold the same one. age: 'all', 'r15', 'r18' or '' (not known);
-- votes: how many gave it stars; site: the shop floor that sells it; lang:
-- the language it is in, when it is one of several editions; root: the code
-- its editions are kept under.
CREATE TABLE work_facts(code TEXT PRIMARY KEY,
  age TEXT NOT NULL DEFAULT '', votes INTEGER NOT NULL DEFAULT 0, site TEXT NOT NULL DEFAULT '',
  lang TEXT NOT NULL DEFAULT '', root TEXT NOT NULL DEFAULT '');
-- The language editions of one work, whether they are here or not.
CREATE TABLE work_editions(root TEXT NOT NULL, code TEXT NOT NULL,
  lang TEXT NOT NULL DEFAULT '', label TEXT NOT NULL DEFAULT '', pos INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY(root, code));
CREATE INDEX work_editions_code ON work_editions(code);
-- Names and lengths of what can be played, in path order: the playing time of
-- every work in a listing is read from this alone.
CREATE INDEX files_lengths ON files(root, rel, name, duration_ms) WHERE is_dir=0 AND kind IN ('audio','video');
