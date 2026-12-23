-- home

-- How often a file was begun again: replaying says something is liked.
ALTER TABLE play_history ADD COLUMN plays INTEGER NOT NULL DEFAULT 1;
-- What a user said about the works offered by "What should I play?".
CREATE TABLE taste_terms(
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  kind TEXT NOT NULL, name TEXT NOT NULL COLLATE NOCASE, weight REAL NOT NULL,
  PRIMARY KEY(user_id, kind, name));
-- DLsite's ranking lists, and when each was last asked for, so it is asked
-- at most once a day.
CREATE TABLE ranking(period TEXT NOT NULL, pos INTEGER NOT NULL, code TEXT NOT NULL,
  title TEXT NOT NULL DEFAULT '', circle TEXT NOT NULL DEFAULT '', PRIMARY KEY(period, pos));
CREATE TABLE ranking_tries(period TEXT PRIMARY KEY, at INTEGER NOT NULL);
