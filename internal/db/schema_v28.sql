-- Subtitles found on the web that a machine translated: looked for again now and
-- then, and replaced once better ones turn up. All found until now came from a
-- site where most are, so every video is looked for once more.
ALTER TABLE sub_searches ADD COLUMN poor INTEGER NOT NULL DEFAULT 0;
UPDATE sub_searches SET poor=found, at=0;
