-- Playlists, star ratings and play history, per user. Files are keyed by
-- (root, rel) like watched, so they survive being re-indexed.
CREATE TABLE playlists(
  id INTEGER PRIMARY KEY,
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  name TEXT NOT NULL, updated_at INTEGER NOT NULL);
CREATE INDEX playlists_user ON playlists(user_id);
CREATE TABLE playlist_items(
  playlist_id INTEGER NOT NULL REFERENCES playlists(id) ON DELETE CASCADE,
  root TEXT NOT NULL, rel TEXT NOT NULL,
  pos INTEGER NOT NULL,
  PRIMARY KEY(playlist_id, root, rel));
CREATE TABLE ratings(
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  root TEXT NOT NULL, rel TEXT NOT NULL,
  stars INTEGER NOT NULL CHECK(stars BETWEEN 1 AND 5),
  PRIMARY KEY(user_id, root, rel));
CREATE TABLE play_history(
  user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  root TEXT NOT NULL, rel TEXT NOT NULL,
  played_at INTEGER NOT NULL,
  PRIMARY KEY(user_id, root, rel));
CREATE INDEX play_history_at ON play_history(user_id, played_at);
