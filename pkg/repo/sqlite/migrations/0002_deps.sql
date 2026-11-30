-- A row means the blocker task must be done before the blocked task is ready.
CREATE TABLE deps (
  blocker_id TEXT NOT NULL REFERENCES tasks(id),
  blocked_id TEXT NOT NULL REFERENCES tasks(id),
  PRIMARY KEY (blocker_id, blocked_id)
);
CREATE INDEX deps_blocked ON deps(blocked_id);
