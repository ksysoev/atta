# atta: High-Level Architecture (Draft)

Status: draft, 2026-11-30

## Purpose and goals

atta is a Go CLI and MCP server that lets many coding agents share one queue of hierarchical tasks. Agents claim ready work atomically, hold leases and resource locks, and receive each task with the context of its ancestors. SQLite is the default backend; Redis/Valkey is the planned central backend behind the same storage interfaces.

The name comes from *Atta*, the leafcutter ant: colonies divide work by caste and coordinate through traces left in a shared environment, with no central boss. atta agents do the same through the shared task board.

**Goals**

- Atomic claim: two agents never get the same task, even when started at the same moment.
- Crash safety: leases expire and release the task and its locks with no manual cleanup.
- Resource locks: a task declares what it touches; conflicting tasks are not offered.
- Hierarchical context: `show --context` assembles goal, constraints and decisions from all ancestors within a token budget.
- Subscription: `next --wait` blocks until a task can be claimed.
- Vendor-neutral: works from any agent that can run a shell command or call MCP (Claude Code, Codex, Gemini CLI).
- Swappable backend via config file or env var.

**Non-goals (v1)**

- Spawning or supervising agents (an orchestrator can be built on top).
- A web UI or human project-management features.
- Git merge of task state; tasks can be exported to Markdown, but SQLite is the source of truth.
- Network file systems for the SQLite file.

## Domain model

Six concepts carry the whole design; everything else derives from them.

| Concept | What it is | Key fields |
| --- | --- | --- |
| Task | A unit of work an agent can claim | id, parent_id, title, body (Markdown), status, priority, labels, created_by |
| Hierarchy | Parent/child tree (epic → task → subtask) | parent_id; a parent is done when all children are done |
| Dependency | Hard ordering between tasks | task_id blocks other_id; only `blocks` gates readiness |
| Resource | Something a task touches | name (`path:pkg/auth`, `db:migrations`, `gpu`), mode (exclusive / shared), count for semaphores |
| Claim (lease) | An agent's time-limited ownership of a task | task_id, agent_id, lease_until, attempt |
| Event | Append-only record of every state change | seq, task_id, kind, actor, payload, at |

**Task status:** `open` → `claimed` → `done` | `failed`; `claimed` → `open` on release or lease expiry; any → `cancelled`. `blocked` is never stored; it is computed from dependencies and locks so it cannot drift.

**Ready task** = status `open`, all `blocks` dependencies done, no open children (leaf), and every declared resource free at claim time.

**Context fields** on each task (used by context assembly): `goal`, `constraints`, `decisions`, and on completion a `summary` written by the agent.

## Architecture

```mermaid
flowchart TB
    shell["Worker agent or human<br/><small>runs atta commands in a shell</small>"]
    host["Agent host<br/><small>Claude Code, Codex or Gemini CLI over MCP</small>"]
    cli["pkg/cmd · cobra CLI<br/><small>flags + viper config, --json output, exit codes</small>"]
    mcp["pkg/mcp · MCP server<br/><small>stdio tools, background lease renewal</small>"]
    subgraph core["pkg/core · business logic; declares the interfaces it consumes"]
        queue["Queue service<br/><small>claim, renew, done, fail; lease and lock rules</small>"]
        ctx["Context builder<br/><small>ancestors, siblings, deps; token budget</small>"]
        wait["Waiter<br/><small>next --wait and watch</small>"]
    end
    ifaces[["core's unexported interfaces: taskStore · claimStore · eventSource"]]
    sqlite["pkg/repo/sqlite · default<br/><small>.atta/atta.db in WAL mode</small>"]
    redis["pkg/repo/redis · M4<br/><small>Lua claims, Streams watch</small>"]
    memory["pkg/repo/memory<br/><small>unit tests, same conformance suite</small>"]

    shell --> cli
    host --> mcp
    cli --> core
    mcp --> core
    core -- calls --> ifaces
    ifaces -. implemented by .-> sqlite
    ifaces -. implemented by .-> redis
    ifaces -. implemented by .-> memory
```

The CLI and MCP server are thin adapters; all rules live in `pkg/core`. The project follows the go-templ `http_api` template: interfaces are declared unexported where they are consumed, every package exposes `New(...)` and its own `Config`, and wiring happens only in `pkg/cmd`.

**Scaffolding from go-templ**

1. Generate from the `http_api` template with go-scaffold (values: `name: atta`, `command: atta`, `repo: github.com/ksysoev/atta`), then run `make init`.
2. Remove `pkg/api` (HTTP) and `pkg/prov/someapi`; v1 has no external providers. Drop `Dockerfile` and `docker.yml` until there is a server to ship.
3. Rename `pkg/repo/user` to `pkg/repo/sqlite` and swap go-redis for `modernc.org/sqlite`; keep the same `New(db)` + unexported DAO-interface pattern.
4. Add `pkg/mcp`, shaped like the telegram template's `pkg/bot`: a transport with its own `Service` interface.
5. Keep `Makefile`, `.golangci.yml`, `.mockery.yaml`, `tests.yml` and `runtime/config.yml` as they are.

```text
cmd/atta/main.go            version/name vars, signal.NotifyContext, cmd.InitCommand(BuildInfo)
runtime/config.yml          example config (template keeps it as the --config sample)

pkg/cmd/init.go             root cobra command, persistent flags, subcommand registration
pkg/cmd/config.go           appConfig composing each package's Config, loaded by viper
pkg/cmd/logger.go           template ContextHandler; adds agent_id and claim_id, writes to stderr
pkg/cmd/wire.go             picks the backend by store.type, builds core.New(...) (template's server.go role)
pkg/cmd/task.go             add, show, tree, note
pkg/cmd/claim.go            next, renew, lock, done, fail, release
pkg/cmd/watch.go            ready, watch
pkg/cmd/mcp.go              `atta mcp`: starts pkg/mcp

pkg/core/svc.go             Service, New(...), unexported consumer interfaces
pkg/core/models.go          Task, Claim, Resource, Event, Filter
pkg/core/errors.go          typed errors and constructors
pkg/core/queue.go           claim, lease and lock rules
pkg/core/context.go         context assembly and token budget
pkg/core/wait.go            next --wait and watch (event hint + poll)

pkg/mcp/server.go           MCP over stdio; declares its own Service interface (like pkg/api)
pkg/mcp/tools.go            atta_next, atta_done, ... handlers, background lease renewal

pkg/repo/sqlite/repo.go     New(db), Config{Dir}, Init/Open per queue, embedded migrations
pkg/repo/sqlite/claim.go    BEGIN IMMEDIATE claim transaction
pkg/repo/memory/repo.go     in-memory backend for tests
pkg/repo/repotest/suite.go  conformance suite every backend's tests run

.mockery.yaml               core: taskStore, claimStore, eventSource; cmd and mcp: Service
Makefile, .golangci.yml     unchanged from the template (test, lint, mocks, fields)
```

One deliberate difference from the template: backends are one package per storage engine (`repo/sqlite`), not per entity (`repo/user`), because a claim must update tasks, claims and locks in a single transaction.

## Storage interfaces

Following go-templ, interfaces live where they are consumed and stay unexported. `pkg/core` declares the three small interfaces it needs from storage, and `pkg/cmd` and `pkg/mcp` each declare a `Service` interface for core, as `pkg/api` does in the template. mockery generates in-package mocks with `EXPECT()` for all of them. Operations are domain-level, so each backend makes them atomic its own way (SQLite transaction, Redis Lua script).

```go
// pkg/core/svc.go

// taskStore reads and writes tasks and their relations.
type taskStore interface {
    CreateTask(ctx context.Context, t *NewTask) (Task, error)
    UpdateTask(ctx context.Context, id ID, p TaskPatch) (Task, error)
    CancelTask(ctx context.Context, id ID, reason string) error
    AddDependency(ctx context.Context, blocker, blocked ID) error
    GetTask(ctx context.Context, id ID) (Task, error)
    ListTasks(ctx context.Context, f Filter) ([]Task, error)
    Ancestors(ctx context.Context, id ID) ([]Task, error) // root first
    Children(ctx context.Context, id ID) ([]Task, error)
}

// claimStore hands out work. Claim is all-or-nothing: the task and every
// declared resource lock are taken in one atomic step, or nothing is.
type claimStore interface {
    Claim(ctx context.Context, agent AgentID, f Filter, lease time.Duration) (Claim, error) // ErrNoReadyTask
    Renew(ctx context.Context, c ClaimToken, lease time.Duration) (Claim, error)            // ErrLeaseLost
    Complete(ctx context.Context, c ClaimToken, summary string) error
    Fail(ctx context.Context, c ClaimToken, reason string, retry bool) error
    Release(ctx context.Context, c ClaimToken) error
    TryAcquire(ctx context.Context, c ClaimToken, r Resource) error // ErrResourceBusy
}

// eventSource streams events after a sequence number. Implementations
// without push support poll; callers treat events as hints.
type eventSource interface {
    Watch(ctx context.Context, afterSeq uint64) (<-chan Event, error)
}

// Service holds the business rules: context assembly, waiting, retries.
type Service struct {
    tasks  taskStore
    claims claimStore
    events eventSource
    cfg    Config
}

// New creates a Service. One backend value usually satisfies all three
// interfaces and is passed three times from pkg/cmd/wire.go.
func New(cfg Config, tasks taskStore, claims claimStore, events eventSource) *Service
```

- `ClaimToken` = task id + claim id; every write after a claim checks it, so an agent whose lease expired gets `ErrLeaseLost` instead of overwriting the next owner's work.
- Expired leases are reclaimed lazily inside `Claim`, so no background process is needed.
- Typed errors (`ErrNoReadyTask`, `ErrLeaseLost`, `ErrResourceBusy`, `ErrNotFound`, `ErrConflict`) live in `pkg/core/errors.go` with constructors and are wrapped with `%w` at each layer.
- `pkg/repo/repotest` holds one conformance suite with its own copy of the contract; every backend's tests run it, so SQLite, memory and later Redis behave the same.

## SQLite backend

Each queue is one SQLite file in WAL mode, `<store.sqlite.dir>/<queue>.db` (default `.atta/atta.db` in the project; `atta --queue review init` creates `.atta/review.db`), and it handles many concurrent `atta` processes; every state change is one short `BEGIN IMMEDIATE` transaction. Driver: `modernc.org/sqlite` (pure Go, no cgo), so `atta` ships as a single static binary.

```sql
CREATE TABLE tasks (
  id          TEXT PRIMARY KEY,          -- short sortable id, e.g. T-0042
  parent_id   TEXT REFERENCES tasks(id),
  title       TEXT NOT NULL,
  body        TEXT NOT NULL DEFAULT '',
  goal        TEXT, constraints TEXT, decisions TEXT, summary TEXT,
  status      TEXT NOT NULL DEFAULT 'open',
  priority    INTEGER NOT NULL DEFAULT 2,
  labels      TEXT NOT NULL DEFAULT '[]', -- JSON array
  created_by  TEXT NOT NULL DEFAULT '',   -- agent identity
  created_at  INTEGER NOT NULL, updated_at INTEGER NOT NULL
);
CREATE INDEX tasks_ready ON tasks(status, priority, created_at);
CREATE INDEX tasks_parent ON tasks(parent_id);

CREATE TABLE deps (
  blocker_id TEXT NOT NULL REFERENCES tasks(id),
  blocked_id TEXT NOT NULL REFERENCES tasks(id),
  PRIMARY KEY (blocker_id, blocked_id)
);

CREATE TABLE task_resources (               -- declared needs
  task_id  TEXT NOT NULL REFERENCES tasks(id),
  resource TEXT NOT NULL,                   -- normalised, e.g. path:pkg/auth
  mode     TEXT NOT NULL DEFAULT 'exclusive', -- exclusive | shared | count
  PRIMARY KEY (task_id, resource)
);

CREATE TABLE claims (
  task_id     TEXT PRIMARY KEY REFERENCES tasks(id),
  claim_id    TEXT NOT NULL,
  agent_id    TEXT NOT NULL,
  lease_until INTEGER NOT NULL,           -- unix ms
  attempt     INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE locks (                        -- held right now
  resource TEXT NOT NULL,
  task_id  TEXT NOT NULL REFERENCES claims(task_id) ON DELETE CASCADE,
  mode     TEXT NOT NULL,
  PRIMARY KEY (resource, task_id)
);

CREATE TABLE semaphores (resource TEXT PRIMARY KEY, capacity INTEGER NOT NULL);

CREATE TABLE events (
  seq     INTEGER PRIMARY KEY AUTOINCREMENT,
  task_id TEXT, kind TEXT NOT NULL, actor TEXT,
  payload TEXT, at INTEGER NOT NULL
);
```

**Connection settings:** `journal_mode=WAL`, `busy_timeout=5000`, `foreign_keys=ON`, `synchronous=NORMAL`. Migrations are embedded with `embed.FS` and versioned with `PRAGMA user_version`.

**Locks cascade from claims:** deleting a claim row (done, failed, released, expired) frees every lock it held in the same transaction.

**Limits:** local disk only (WAL needs shared memory, so no NFS/SMB). Expected comfort zone: tens of agents, tens of thousands of tasks.

## Claim, leases and resource locks

A claim is one `BEGIN IMMEDIATE` transaction that either takes the task and all its locks or changes nothing; because a task never waits while holding a partial lock set, deadlock is impossible.

**Claim steps (inside one transaction)**

1. Reclaim expired leases: delete `claims` rows with `lease_until < now` (locks cascade), set those tasks back to `open`, write `lease_expired` events.
2. Select candidates: open leaf tasks matching the filter, with no unfinished `blocks` dependency, ordered by priority then age, limit ~50.
3. For each candidate, check its declared resources against `locks`:
   1. exclusive conflicts with any holder of an overlapping resource;
   2. shared conflicts only with an exclusive holder;
   3. count conflicts when holders ≥ `semaphores.capacity`.
4. First candidate with no conflict: insert `claims` row, insert its `locks` rows, set status `claimed`, write `claimed` event, commit.
5. No candidate fits: commit (step 1 still counts) and return `ErrNoReadyTask` with the blocking reasons for `atta ready --explain`.

**Resource overlap** uses hierarchical prefixes, not globs: `path:pkg/auth` overlaps `path:pkg/auth/jwt` and `path:pkg`, never `path:pkg/authz`. Names are normalised (clean path, no trailing slash) when declared.

**Inheritance:** a child task may use resources its parent declared; while the parent is claimed as a coordinator, its own locks do not block its children.

**Leases**

- Default lease 10 min, set per claim; agents renew with `atta renew` (or the MCP server renews while the session is alive).
- `Renew`, `Complete`, `Fail` check `claim_id`; a stale token gets `ErrLeaseLost`.
- `Fail(retry=true)` reopens the task with `attempt+1`; after `max_attempts` (default 3) it stays `failed` for a human.

**Dynamic locks:** `atta lock <res> --try` adds a resource to a running claim. If busy, the agent should record the resource on its task, release, and let the queue reschedule it, never wait while holding locks.

**Starvation guard:** once an exclusive request has waited longer than `starvation_after` (default 5 min), new shared locks on that resource are refused until it is served.

## Subscriptions

Agents are turn-based and cannot hold a subscription open, so "subscribe" means a blocking `atta next --wait` that returns exactly one claimed task, plus an `atta watch` event stream for supervisors and humans.

**`atta next --wait --timeout 10m`**

1. Try `Claim`; on success print the task with its context and exit 0.
2. Otherwise wait for a wake-up: a new event in `events`, or the poll tick, or the timeout.
3. On timeout exit with code 3 (`no work`), so agent instructions can say "if exit code 3, stop".

**Wake-up sources for SQLite**

- `fsnotify` on the `.atta/` directory (the `-wal` file changes on every commit). Treated as a hint only.
- Poll fallback every 2 s, with jitter, that reads `max(seq)` from `events`; a cheap indexed query.
- After a wake-up, always re-run `Claim`; never act on event contents. Lost or merged fs events cost at most one poll interval.

**`atta watch [--after SEQ] [--json]`** streams events as JSON lines for orchestrators, dashboards or an `atta watch | spawn-agent` loop. Consumers store the last `seq` to resume without gaps.

**Later (Redis backend):** `Watch` uses Streams (`XREAD BLOCK`), so wake-ups are pushed with no polling; the CLI contract stays the same.

## Hierarchical context

`atta show <id> --context [--budget 4000]` turns the task tree into one Markdown brief that an agent can read as its prompt; this is the feature other tools lack. Assembly lives in `pkg/core/context.go` and only uses `taskStore`, so it works the same on every backend.

**Brief layout, most important first**

1. The task itself: title, body, acceptance criteria, declared resources.
2. Ancestors from root down: each one's `goal`, `constraints`, `decisions`.
3. Done siblings: their `summary` (what was already built, what was decided).
4. Blocking dependencies that are done: their `summary`.
5. Open siblings: title only, so the agent knows what not to do.

**Budget rule:** sections are added in that order. When the token estimate passes the budget, lower sections are cut first: open siblings, then old sibling summaries, then middle ancestors' details. The task itself and the root goal are never cut. Token count is estimated (chars / 4) in v1, with a pluggable `Counter` interface for exact tokenizers later.

**Writing context back:** `atta done <id> --summary "..."` is required (an empty summary is rejected). `atta note <id> --decision "..."` appends to `decisions` so later siblings inherit it. This is how knowledge moves between agents without them talking to each other.

## CLI and MCP server

Every command prints human text by default and stable JSON with `--json`; the MCP server exposes the same operations as tools, so CLI and MCP share one code path through `pkg/core`.

| Command | Who uses it | What it does |
| --- | --- | --- |
| `atta init` | human | Creates `.atta/`, the database, and an agent snippet for AGENTS.md / CLAUDE.md |
| `atta add "title" [--parent ID] [--needs res] [--blocks ID] [--goal ...]` | human, planner agent | Creates a task; `--from-file plan.md` imports a tree |
| `atta block BLOCKER BLOCKED` | human, planner agent | Records that BLOCKER must be done before BLOCKED; rejects cycles |
| `atta ready [--label L] [--explain]` | both | Lists claimable tasks; `--explain` shows why others are blocked |
| `atta next [--wait] [--label L] [--lease 10m]` | worker agent | Claims one task, prints it with context, returns the claim token |
| `atta show ID [--context] [--budget N]` | both | Shows a task, or its full context brief |
| `atta renew` / `atta lock RES --try` | worker agent | Extends the lease / adds a resource lock |
| `atta done --summary ...` / `atta fail --reason ... [--retry]` / `atta release` | worker agent | Ends the claim and frees its locks |
| `atta note ID --decision ...` | both | Appends a decision that descendants inherit |
| `atta tree [ID]` / `atta watch` | human, orchestrator | Shows the hierarchy / streams events |
| `atta mcp` | agent host | Runs the MCP server over stdio |
| `atta export --md DIR` | human | Writes tasks as Markdown for review or git |

**Agent identity:** `--agent` flag, else `ATTA_AGENT`, else `hostname:pid`. The claim token from `next` is kept in `ATTA_CLAIM` or `.atta/claims/<agent>` so later commands find it without arguments.

**Exit codes:** 0 ok, 1 error, 2 usage, 3 no work, 4 lease lost, 5 resource busy; agent instructions can branch on them.

**MCP server:** tools `atta_next`, `atta_show`, `atta_done`, `atta_fail`, `atta_add`, `atta_ready`, `atta_note`. It renews the lease in the background while the session is open, which removes the most common agent mistake (forgetting to renew).

## Configuration

Configuration follows the template's `pkg/cmd/config.go`: viper reads one YAML or JSON file into an `appConfig` struct that composes each package's own `Config`, and environment variables override any key (`.` becomes `_`). Switching from SQLite to Redis is one key: `store.type`.

**Flags (from the template):** `--config`, `--log-level`, `--log-text`; atta adds `--queue`, `--agent` and `--json`. Precedence: flags → env → config file → defaults. Two changes from the template: `--config` defaults to `.atta/config.yml` (the template's `runtime/config.yml` stays as the example), and env vars get an `ATTA_` prefix (`ATTA_STORE_TYPE`) because agents run in shells full of unrelated variables.

```yaml
# .atta/config.yml  (example kept in runtime/config.yml)
agent: ""                      # ATTA_AGENT; default hostname:pid
queue_name: atta               # --queue, ATTA_QUEUE; [a-z0-9_-]+
store:
  type: sqlite                 # ATTA_STORE_TYPE: sqlite | redis | memory
  sqlite:
    dir: .atta                 # ATTA_STORE_SQLITE_DIR; one <queue>.db file per queue
  redis:                       # M4; same shape as the template's RedisConfig
    addr: 127.0.0.1:6379
    password:
queue:
  lease: 10m
  max_attempts: 3
  starvation_after: 5m
  poll_interval: 2s
  use_fsnotify: true
  semaphores:
    gpu: 2
    staging-env: 1
context:
  budget_tokens: 4000
```

```go
// pkg/cmd/config.go
type appConfig struct {
    Store   storeConfig        `mapstructure:"store"`
    Agent   string             `mapstructure:"agent"`
    Context core.ContextConfig `mapstructure:"context"`
    Queue   core.Config        `mapstructure:"queue"`
}

type storeConfig struct {
    Type   string        `mapstructure:"type"`
    Redis  RedisConfig   `mapstructure:"redis"`
    SQLite sqlite.Config `mapstructure:"sqlite"`
}
```

**Backend selection:** `pkg/cmd/wire.go` switches on `store.type` and builds the matching repo, the same place the template's `server.go` builds the Redis client and calls `user.New(rdb)`. Core never imports a backend; adding one means a new `pkg/repo/<engine>` package plus one case in `wire.go`.

**Logging:** the template's `ContextHandler` on `log/slog`, text or JSON via `--log-text`, with two changes. It writes to stderr instead of stdout, so agents can parse `--json` output. It adds `agent_id` and `claim_id` from the context instead of the HTTP `req_id`.

## Roadmap and open questions

Ship a usable single-machine MVP first, then prove it with real agents before adding Redis.

1. **M1, core + SQLite:** domain model, storage interfaces, SQLite backend, conformance tests, `init/add/ready/next/show/done/fail`.
2. **M2, locks and leases:** resources, semaphores, lease expiry, `renew`, `lock --try`, `ready --explain`.
3. **M3, agents:** `next --wait`, context assembly, MCP server with auto-renew, AGENTS.md snippet. Gate: run 3+ agents on a real project for a week.
4. **M4, central backend:** Redis/Valkey with Lua claims and Streams `Watch`, passing the same conformance suite.
5. **M5, extras:** `export --md`, plan import, `atta watch`-driven spawner example.

**Open questions**

- [ ] Should a claimed parent (coordinator) be a first-class role, or are parents never claimed?
- [ ] Is chars / 4 good enough for the context budget, or is a real tokenizer needed in v1?
- [ ] Should declared resources be suggested automatically (e.g. from files a previous attempt touched)?
- [x] Is one shared database per repo enough, or do users need several named queues? Named queues, one SQLite file each, chosen with `--queue`.
