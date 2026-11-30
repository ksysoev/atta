# atta

A task colony for coding agents: claim, lock, and share context.

atta is a CLI and MCP server that lets many coding agents (Claude Code, Codex, Gemini CLI, ...) work from one shared queue of hierarchical tasks:

- **Atomic claims with leases**: two agents never take the same task, and a crashed agent's work returns to the queue.
- **Resource locks**: tasks declare what they touch (`path:pkg/auth`, `db:migrations`), and conflicting tasks wait.
- **Hierarchical context**: each task comes with the goals, constraints and decisions of its ancestors and the summaries of finished siblings.
- **Subscription**: `atta next --wait` blocks until work is ready.
- **Pluggable storage**: SQLite by default, Redis/Valkey planned for multi-machine setups.

> Status: design phase. See [docs/architecture.md](docs/architecture.md).

## Getting started

```sh
go build ./cmd/atta

./atta init                          # creates the default queue: .atta/atta.db
./atta add "Epic"                    # prints the new task ID: T-0001
./atta add "Sub" --parent T-0001     # T-0002, a child of T-0001
./atta show T-0001                   # the task, its status and its children
./atta show T-0001 --json            # the same as JSON
./atta add "Schema" --blocks T-0002  # T-0003, which must be done before T-0002
./atta block T-0003 T-0001           # record that an existing task blocks another
./atta ready                         # tasks that can be claimed now, most urgent first
./atta tree                          # the hierarchy; open tasks with unfinished blockers show [blocked]
```

`add` also takes `--body`, `--goal`, `--constraints`, `--decisions`, `--priority` (default 2, lower is more urgent), a repeatable `--label` and a repeatable `--blocks ID`. A dependency that would make two tasks wait on each other, through blockers or children, is rejected with exit code 1: a task cannot block itself, its own descendants, or any task it already waits on. `ready` lists open tasks whose blockers and children are all done, ordered by priority then age, and takes `--label L` to filter; `tree [ID]` prints the whole hierarchy or the subtree under ID. Both print a JSON array with `--json`. Each queue is its own SQLite file `<store.sqlite.dir>/<queue>.db`; pick one with `--queue` or `ATTA_QUEUE` (default `atta`; names match `[a-z0-9_-]+`), e.g. `atta --queue review init`. Changes are recorded under the agent identity from `--agent` or `ATTA_AGENT` (default `hostname:pid`).

The default backend is SQLite (`store.type: sqlite`). `store.type: memory` (`ATTA_STORE_TYPE=memory`) keeps tasks only for the lifetime of one process, so every CLI invocation starts with an empty queue; it is meant for tests, not for real work.

## Development

```sh
go build ./cmd/atta   # build the CLI
make test             # unit tests with the race detector
make lint             # golangci-lint
```

atta reads `.atta/config.yml` when it exists (see [runtime/config.yml](runtime/config.yml) for an example, or pass `--config`). Any key can be overridden with an `ATTA_`-prefixed environment variable (`ATTA_LOG_LEVEL=debug`) or a flag (`--log-level debug`); flags win over environment variables, which win over the file. Logs go to stderr, so stdout carries only command output (`--json` for machine-readable output).

Exit codes: 0 ok, 1 error, 2 usage error.

## License

atta is licensed under the MIT License. See [LICENSE](LICENSE) for details.
