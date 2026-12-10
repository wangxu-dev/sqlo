# sqlo

[简体中文](README.zh-CN.md)

**A zero-daemon, single-binary SQL MCP relay & permission gate for PostgreSQL and SQLite.**

## Why sqlo? (Vision)

Most database MCP tools are either enterprise API gateways (requiring users, roles, API keys, and background daemons) or heavy desktop IDEs.

**sqlo** is built for a simpler, personal workflow:

- **Relay, not IDE**: Operating databases is the AI Agent's job. Modern LLMs already write better SQL (including `information_schema`, `pg_catalog`, `sqlite_master`, `PRAGMA`) than restricted wrapper tools. `sqlo` simply relays SQL and enforces safety.
- **Zero daemon, zero ceremony**: No background service, no login, no RBAC, no telemetry. `sqlo` starts over `stdio` when your Agent needs it and exits when done; `sqlo web` opens a local UI on demand and stops on `Ctrl+C`.
- **Engine-level safety, not regex**: Read-only is enforced by the database kernel itself (`default_transaction_read_only=on` + `BEGIN TRANSACTION READ ONLY` for PostgreSQL; `PRAGMA query_only(1)` for SQLite) — never fragile SQL string matching.
- **Two clear modes**: `readonly` and `readwrite`. Split into `query` (always read-only, safe to auto-approve) and `execute` (write/DDL, only on `readwrite` connections).

## Features

- **Single binary (`CGO_ENABLED=0`)**: Pure Go with `pgx/v5` and `modernc.org/sqlite`.
- **3 atomic MCP tools**:
  - `list_connections` — returns connection IDs, drivers, modes, and notes (never exposes DSNs or credentials).
  - `query` — engine-enforced read-only SQL with timeout and row-limit protection.
  - `execute` — write / DDL SQL, allowed only on `readwrite` connections (supports `RETURNING`).
- **Embedded Web UI (`sqlo web`)**: Zero-build, bilingual (`zh`/`en`), light/dark adaptive connection manager with in-place connection testing and one-click MCP config copy.
- **Live config sharing**: Stored in `~/.config/sqlo/sqlo.db` (SQLite WAL mode, `0600`), so changes made in `sqlo web` take effect immediately for running `sqlo` stdio sessions.

## Install

### Download binary

Grab the latest archive from [GitHub Releases](https://github.com/wangxu-dev/sqlo/releases) and place `sqlo` on your `PATH`.

### Go install

```bash
go install github.com/wangxu-dev/sqlo/cmd/sqlo@latest
```

### Build from source

```bash
git clone https://github.com/wangxu-dev/sqlo.git
cd sqlo
make link   # builds ./bin/sqlo and symlinks to ~/.local/bin/sqlo
```

## Usage

```bash
# Manage connections in foreground Web UI (Ctrl+C to stop)
sqlo web

# Run MCP server over stdio (default)
sqlo
```

### MCP Client Config

```json
{
  "mcpServers": {
    "sqlo": {
      "command": "sqlo"
    }
  }
}
```

### Environment Variables in DSN

Use `${VAR_NAME}` in DSNs to avoid storing secrets in plaintext (literal `$` characters outside `${...}` are preserved):

```text
postgres://app:${DB_PASSWORD}@127.0.0.1:5432/mydb?sslmode=disable
```

## License

[MIT](LICENSE)
