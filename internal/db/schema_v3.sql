-- Large thumbnails and hover sprites are now made only on demand. Drop the
-- ones a full-library background pass had already queued; a page that needs
-- one asks for it again at a higher priority.
DELETE FROM jobs
 WHERE kind = 'thumb'
   AND state = 'queued'
   AND priority <= 10
   AND arg NOT IN ('256', 'art256');
