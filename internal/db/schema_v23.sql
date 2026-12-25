-- Folders an account is limited to (internal/db/scoped.go). limited says that
-- it is: without a row in account_folders such an account sees nothing, never
-- everything. The rows follow a renamed or moved folder, as all paths do.
ALTER TABLE users ADD COLUMN limited INTEGER NOT NULL DEFAULT 0;
CREATE TABLE account_folders(user_id INTEGER NOT NULL, root TEXT NOT NULL, rel TEXT NOT NULL,
  PRIMARY KEY(user_id, root, rel)) WITHOUT ROWID;
