-- How many text subtitle streams a video has inside (NULL: not looked at yet),
-- for the search filter "Has subtitles".
ALTER TABLE files ADD COLUMN text_subs INTEGER;
ALTER TABLE trash_files ADD COLUMN text_subs INTEGER;
CREATE INDEX files_text_subs ON files(root, parent_rel, name) WHERE kind='video' AND text_subs>0;
