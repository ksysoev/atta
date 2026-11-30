# atta

A task colony for coding agents: claim, lock, and share context.

atta is a CLI and MCP server that lets many coding agents (Claude Code, Codex, Gemini CLI, ...) work from one shared queue of hierarchical tasks:

- **Atomic claims with leases**: two agents never take the same task, and a crashed agent's work returns to the queue.
- **Resource locks**: tasks declare what they touch (`path:pkg/auth`, `db:migrations`), and conflicting tasks wait.
- **Hierarchical context**: each task comes with the goals, constraints and decisions of its ancestors and the summaries of finished siblings.
- **Subscription**: `atta next --wait` blocks until work is ready.
- **Pluggable storage**: SQLite by default, Redis/Valkey planned for multi-machine setups.

> Status: design phase. See [docs/architecture.md](docs/architecture.md).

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
