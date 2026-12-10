package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"

	"github.com/mark3labs/mcp-go/mcp"
	"github.com/mark3labs/mcp-go/server"

	"github.com/wangxu-dev/sqlo/internal/db"
	"github.com/wangxu-dev/sqlo/internal/store"
)

// Server exposes sqlo's 3 atomic MCP tools over stdio.
type Server struct {
	store     *store.Store
	engine    *db.Engine
	mcpServer *server.MCPServer
}

// NewServer constructs an MCP Server backed by st and eng.
func NewServer(st *store.Store, eng *db.Engine, version string) *Server {
	s := &Server{
		store:  st,
		engine: eng,
	}

	ms := server.NewMCPServer(
		"sqlo",
		version,
		server.WithToolCapabilities(false),
	)

	ms.AddTool(
		mcp.NewTool("list_connections",
			mcp.WithDescription("List configured database connections (id, driver, mode, description, limits). Never returns credentials or DSNs."),
		),
		s.handleListConnections,
	)

	ms.AddTool(
		mcp.NewTool("query",
			mcp.WithDescription("Execute a read-only SQL query enforced at the database engine level. Use for SELECT queries, EXPLAIN, and schema inspection (e.g. information_schema, pg_catalog, sqlite_master, PRAGMA table_info)."),
			mcp.WithString("connection",
				mcp.Required(),
				mcp.Description("Connection ID from list_connections"),
			),
			mcp.WithString("sql",
				mcp.Required(),
				mcp.Description("Read-only SQL query to execute"),
			),
			mcp.WithNumber("max_rows",
				mcp.Description("Optional maximum rows to return (overrides connection default)"),
			),
			mcp.WithNumber("timeout_seconds",
				mcp.Description("Optional timeout in seconds (overrides connection default)"),
			),
		),
		s.handleQuery,
	)

	ms.AddTool(
		mcp.NewTool("execute",
			mcp.WithDescription("Execute a write or DDL SQL statement (INSERT, UPDATE, DELETE, CREATE, ALTER, DROP). Only allowed on connections configured in readwrite mode."),
			mcp.WithString("connection",
				mcp.Required(),
				mcp.Description("Connection ID from list_connections (must be in readwrite mode)"),
			),
			mcp.WithString("sql",
				mcp.Required(),
				mcp.Description("Write or DDL SQL statement to execute"),
			),
			mcp.WithNumber("timeout_seconds",
				mcp.Description("Optional timeout in seconds (overrides connection default)"),
			),
		),
		s.handleExecute,
	)

	s.mcpServer = ms
	return s
}

// MCPServer returns the underlying mcp-go server (useful for testing).
func (s *Server) MCPServer() *server.MCPServer {
	return s.mcpServer
}

// ServeStdio runs the MCP server over os.Stdin and os.Stdout.
// All error logging goes to os.Stderr so stdout remains pure JSON-RPC.
func (s *Server) ServeStdio(ctx context.Context) error {
	stdio := server.NewStdioServer(s.mcpServer)
	stdio.SetErrorLogger(log.New(os.Stderr, "[sqlo] ", log.LstdFlags))
	return stdio.Listen(ctx, os.Stdin, os.Stdout)
}

type connectionSummary struct {
	ID             string `json:"id"`
	Driver         string `json:"driver"`
	Mode           string `json:"mode"`
	Description    string `json:"description"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	MaxRows        int    `json:"max_rows"`
}

func (s *Server) handleListConnections(ctx context.Context, _ mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	conns, err := s.store.List(ctx)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("failed to list connections: %v", err)), nil
	}

	summaries := make([]connectionSummary, 0, len(conns))
	for _, c := range conns {
		summaries = append(summaries, connectionSummary{
			ID:             c.ID,
			Driver:         c.Driver,
			Mode:           c.Mode,
			Description:    c.Description,
			TimeoutSeconds: c.TimeoutSeconds,
			MaxRows:        c.MaxRows,
		})
	}

	return jsonResult(map[string]any{
		"connections": summaries,
	})
}

func (s *Server) handleQuery(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	connID, err := req.RequireString("connection")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	sqlText, err := req.RequireString("sql")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	conn, err := s.store.Get(ctx, connID)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	opts := db.QueryOptions{
		MaxRows:        req.GetInt("max_rows", 0),
		TimeoutSeconds: req.GetInt("timeout_seconds", 0),
	}

	res, err := s.engine.Query(ctx, conn, sqlText, opts)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	return jsonResult(map[string]any{
		"connection":  conn.ID,
		"driver":      conn.Driver,
		"columns":     res.Columns,
		"rows":        res.Rows,
		"row_count":   res.RowCount,
		"truncated":   res.Truncated,
		"duration_ms": res.DurationMs,
	})
}

func (s *Server) handleExecute(ctx context.Context, req mcp.CallToolRequest) (*mcp.CallToolResult, error) {
	connID, err := req.RequireString("connection")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}
	sqlText, err := req.RequireString("sql")
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	conn, err := s.store.Get(ctx, connID)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	opts := db.QueryOptions{
		TimeoutSeconds: req.GetInt("timeout_seconds", 0),
	}

	res, err := s.engine.Execute(ctx, conn, sqlText, opts)
	if err != nil {
		return mcp.NewToolResultError(err.Error()), nil
	}

	payload := map[string]any{
		"connection":  conn.ID,
		"driver":      conn.Driver,
		"duration_ms": res.DurationMs,
	}
	if len(res.Columns) > 0 {
		payload["columns"] = res.Columns
		payload["rows"] = res.Rows
		payload["row_count"] = res.RowCount
		payload["truncated"] = res.Truncated
	} else {
		payload["rows_affected"] = res.RowsAffected
	}

	return jsonResult(payload)
}

func jsonResult(v any) (*mcp.CallToolResult, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return mcp.NewToolResultError(fmt.Sprintf("marshal result: %v", err)), nil
	}
	return mcp.NewToolResultText(string(b)), nil
}
