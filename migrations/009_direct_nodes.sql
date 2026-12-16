CREATE TABLE direct_nodes (
  id TEXT PRIMARY KEY NOT NULL,
  revision INTEGER NOT NULL CHECK(revision > 0),
  payload BLOB NOT NULL
);
PRAGMA user_version = 9;
