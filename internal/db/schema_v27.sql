-- Videos whose subtitles were looked for on the web (internal/jsubs), so none
-- is asked about over and over. found: how many were kept.
CREATE TABLE sub_searches(root TEXT NOT NULL, rel TEXT NOT NULL, code TEXT NOT NULL, found INTEGER NOT NULL, at INTEGER NOT NULL,
  PRIMARY KEY(root, rel)) WITHOUT ROWID;
-- Subtitles found that way, not added by anybody.
ALTER TABLE subtitle_added ADD COLUMN web INTEGER NOT NULL DEFAULT 0;
-- JAV goes by its Japanese title now (the Chinese one is in title_zht), the
-- English one beside it, as for the others.
UPDATE works SET title=alt_title, alt_title=title WHERE source='r18' AND alt_title<>'';
-- Whether Google Colab may write the Chinese while the computer for ASMR is off.
ALTER TABLE hear_settings ADD COLUMN colab INTEGER NOT NULL DEFAULT 0;
