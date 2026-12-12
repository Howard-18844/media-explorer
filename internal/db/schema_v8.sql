-- Which set of details a work was saved with. Works saved before author,
-- scenario, illustration and music were kept (0) are looked up once more.
ALTER TABLE works ADD COLUMN details INTEGER NOT NULL DEFAULT 0;
-- Searching by release month.
CREATE INDEX works_released ON works(released) WHERE state='ok';
