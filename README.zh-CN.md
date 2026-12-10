# sqlo

[English](README.md)

**零常驻进程、单二进制的 PostgreSQL / SQLite 数据库 MCP 中转与权限闸门。**

## 愿景与设计理念

市面上的数据库 MCP 工具大多要么偏企业级 API 网关（需要配用户、角色、API Key、后台守护进程），要么想把数据库管理、表浏览全做进去。

**sqlo** 追求一种更纯粹的个人工作流：

- **只做中转，不做 IDE**：操作数据库不是它的任务，现代大模型自己写 SQL（包括查 `information_schema`、`pg_catalog`、`sqlite_master`、`PRAGMA`）比套一层受限工具更全面。`sqlo` 只负责把 SQL 安全地传给数据库并把结果传回来。
- **零常驻、零仪式感**：没有后台守护进程、没有登录、没有角色权限体系、没有遥测。Agent 需要时通过 `stdio` 拉起，结束即退出；需要管理连接时敲一下 `sqlo web`，改完 `Ctrl+C` 关掉即可。
- **引擎级只读，不靠正则猜**：只读约束直接交给数据库内核（PostgreSQL 使用 `default_transaction_read_only=on` + `BEGIN TRANSACTION READ ONLY`；SQLite 使用 `PRAGMA query_only(1)`），不靠脆弱的 SQL 字符串匹配。
- **读写分离，边界清晰**：连接只有 `readonly` / `readwrite` 两种模式；MCP 工具拆成 `query`（永远只读，可放心设为自动放行）和 `execute`（仅 `readwrite` 连接可用，方便客户端弹窗确认）。

## 核心特性

- **纯 Go 单二进制（`CGO_ENABLED=0`）**：基于 `pgx/v5` 与 `modernc.org/sqlite`，跨平台无 CGO 依赖。
- **3 个原子 MCP 工具**：
  - `list_connections` — 列出连接 ID、驱动、模式与备注（绝不暴露 DSN 或密码）。
  - `query` — 数据库引擎层强制只读的 SQL 查询，带超时与行数上限保护。
  - `execute` — 写操作 / DDL，仅限 `readwrite` 连接（支持 `RETURNING`）。
- **内嵌极简 Web UI（`sqlo web`）**：零前端构建链，支持中/英双语、深/浅色切换、就地连通测试与一键复制 MCP 配置。
- **配置热生效**：保存在 `~/.config/sqlo/sqlo.db`（SQLite WAL 模式，`0600`），在 `sqlo web` 里修改连接后，运行中的 `sqlo` stdio 会话无需重启即可生效。

## 安装

### 下载预编译二进制

前往 [GitHub Releases](https://github.com/wangxu-dev/sqlo/releases) 下载对应平台压缩包，将 `sqlo` 放到 `PATH` 中。

### Go 安装

```bash
go install github.com/wangxu-dev/sqlo/cmd/sqlo@latest
```

### 源码构建并软链

```bash
git clone https://github.com/wangxu-dev/sqlo.git
cd sqlo
make link   # 编译 ./bin/sqlo 并软链到 ~/.local/bin/sqlo
```

## 使用

```bash
# 启动前台 Web 管理页（Ctrl+C 退出）
sqlo web

# 以 stdio 模式运行 MCP（默认）
sqlo
```

### MCP 客户端配置

```json
{
  "mcpServers": {
    "sqlo": {
      "command": "sqlo"
    }
  }
}
```

### DSN 环境变量

DSN 支持 `${VAR_NAME}` 占位符（不会误伤密码中的普通 `$` 字符）：

```text
postgres://app:${DB_PASSWORD}@127.0.0.1:5432/mydb?sslmode=disable
```

## 开源协议

[MIT](LICENSE)
