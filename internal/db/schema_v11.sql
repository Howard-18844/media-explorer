-- How loud each audio track is, measured in the background (EBU R128). size
-- and mtime say which version of the file was measured; lufs is NULL when
-- there is nothing to measure (no sound, silence, unreadable).
CREATE TABLE loudness(root TEXT NOT NULL, rel TEXT NOT NULL,
  size INTEGER NOT NULL, mtime INTEGER NOT NULL,
  lufs REAL, at INTEGER NOT NULL,
  PRIMARY KEY(root, rel));
