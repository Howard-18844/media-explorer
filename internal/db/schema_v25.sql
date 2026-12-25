-- Subtitles made from the sound (internal/hear). subtitle_added.heard marks
-- the one the app made; asking again replaces that one.
ALTER TABLE subtitle_added ADD COLUMN heard INTEGER NOT NULL DEFAULT 0;

-- One task per song or video. gen counts the times it was started over, so
-- work that was under way for an older asking is thrown away. found is the
-- language heard when it was asked to find out. version is of the media file.
-- AUTOINCREMENT: the number of a task called off is never used again.
CREATE TABLE hear_tasks(id INTEGER PRIMARY KEY AUTOINCREMENT, root TEXT NOT NULL, rel TEXT NOT NULL,
  lang TEXT NOT NULL, model TEXT NOT NULL DEFAULT '', state TEXT NOT NULL CHECK(state IN ('waiting','done','failed')),
  direct INTEGER NOT NULL DEFAULT 0, gen INTEGER NOT NULL DEFAULT 0, version TEXT NOT NULL DEFAULT '',
  found TEXT NOT NULL DEFAULT '', total_ms INTEGER NOT NULL DEFAULT 0, done_ms INTEGER NOT NULL DEFAULT 0,
  problem TEXT NOT NULL DEFAULT '', user_id INTEGER NOT NULL DEFAULT 0, at INTEGER NOT NULL, UNIQUE(root, rel));
CREATE INDEX hear_tasks_waiting ON hear_tasks(direct, at) WHERE state='waiting';

-- What was heard in each finished part, kept until the task is started over.
CREATE TABLE hear_parts(task INTEGER NOT NULL REFERENCES hear_tasks(id) ON DELETE CASCADE,
  start_ms INTEGER NOT NULL, end_ms INTEGER NOT NULL, lines TEXT NOT NULL,
  PRIMARY KEY(task, start_ms)) WITHOUT ROWID;

-- Seconds of sound done per second of work, by model ('remote': the other computer).
CREATE TABLE hear_speed(model TEXT PRIMARY KEY, speed REAL NOT NULL) WITHOUT ROWID;

-- What an admin chose; one row. asmr is the address of the computer that
-- writes Chinese for Japanese voices (tools/asmr).
CREATE TABLE hear_settings(id INTEGER PRIMARY KEY CHECK(id=1), model TEXT NOT NULL,
  threads INTEGER NOT NULL, address TEXT NOT NULL, asmr TEXT NOT NULL DEFAULT '');
