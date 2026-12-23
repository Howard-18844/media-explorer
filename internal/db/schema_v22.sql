-- Who asked for a translation, so one account can't fill the queue. 0: not
-- recorded (asked before this).
ALTER TABLE subtitle_tasks ADD COLUMN user_id INTEGER NOT NULL DEFAULT 0;
