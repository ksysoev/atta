-- Tasks form a tree through parent_id; rowid order is creation order.
CREATE TABLE tasks (
  id          TEXT PRIMARY KEY,          -- T-0001, allocated from counters
  parent_id   TEXT REFERENCES tasks(id),
  title       TEXT NOT NULL,
  body        TEXT NOT NULL DEFAULT '',
  goal        TEXT NOT NULL DEFAULT '',
  constraints TEXT NOT NULL DEFAULT '',
  decisions   TEXT NOT NULL DEFAULT '',
  summary     TEXT NOT NULL DEFAULT '',
  status      TEXT NOT NULL DEFAULT 'open',
  priority    INTEGER NOT NULL DEFAULT 2,
  labels      TEXT NOT NULL DEFAULT '[]', -- JSON array
  created_by  TEXT NOT NULL DEFAULT '',
  created_at  INTEGER NOT NULL,          -- unix ms
  updated_at  INTEGER NOT NULL           -- unix ms
);
CREATE INDEX tasks_ready ON tasks(status, priority, created_at);
CREATE INDEX tasks_parent ON tasks(parent_id);

CREATE TABLE events (
  seq     INTEGER PRIMARY KEY AUTOINCREMENT,
  task_id TEXT,
  kind    TEXT NOT NULL,
  actor   TEXT,
  payload TEXT,
  at      INTEGER NOT NULL               -- unix ms
);
CREATE INDEX events_task ON events(task_id, seq);

-- Monotonic counters, e.g. the task id sequence; values are never reused.
CREATE TABLE counters (
  name  TEXT PRIMARY KEY,
  value INTEGER NOT NULL
);
