-- Names and details are indexed with every character in one form (package
-- fold), so simplified Chinese, traditional Chinese and Japanese spellings
-- find each other.
DROP TRIGGER files_fts_ins;
DROP TRIGGER files_fts_upd;
DELETE FROM files_fts;
INSERT INTO files_fts(rowid, name) SELECT id, me_fold(name) FROM files;
CREATE TRIGGER files_fts_ins AFTER INSERT ON files BEGIN
  INSERT INTO files_fts(rowid, name) VALUES(new.id, me_fold(new.name));
END;
CREATE TRIGGER files_fts_upd AFTER UPDATE OF name ON files WHEN old.name IS NOT new.name BEGIN
  UPDATE files_fts SET name = me_fold(new.name) WHERE rowid = new.id;
END;
UPDATE works SET search = me_fold(search);
