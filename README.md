# sqlo

Zero-daemon, single-binary (`CGO_ENABLED=0`) SQL MCP relay and local connection manager for PostgreSQL and SQLite.

## Design

- **No background daemon**: `sqlo` runs on-demand via `stdio` for AI Agents; `sqlo web` runs a foreground UI (`127.0.0.1:8088`) and exits on `Ctrl+C`.
- **3 atomic MCP tools**:
  - `list_connections`: lists configured connections (`id`, `driver`, `mode`, `description`, limits) — never exposes DSNs or credentials.
  - `query`: runs read-only SQL enforced by the database engine (`BEGIN TRANSACTION READ ONLY` + `default_transaction_read_only=on` for PostgreSQL; `PRAGMA query_only(1)` for SQLite).
  - `execute`: runs write / DDL SQL, only allowed when a connection is switched to `readwrite`.
- **Live config sharing**: stores connections in `~/.config/sqlo/sqlo.db` (SQLite WAL mode, `0600`), so edits made in `sqlo web` take effect immediately for running `sqlo` stdio processes.

## Build

```bash
make build
# outputs ./bin/sqlo
```

## Usage

```bash
# Manage connections in foreground Web UI
./bin/sqlo web

# Run MCP stdio server (default)
./bin/sqlo
```

### MCP Client Config

```json
{
  "mcpServers": {
    "sqlo": {
      "command": "/path/to/sqlo"
    }
  }
}
```
