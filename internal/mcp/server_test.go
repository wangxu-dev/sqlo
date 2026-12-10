package mcp

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	mcplib "github.com/mark3labs/mcp-go/mcp"

	"github.com/wangxu-dev/sqlo/internal/db"
	"github.com/wangxu-dev/sqlo/internal/store"
)

func TestMCPToolsAndCredentialSafety(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open store: %v", err)
	}
	defer st.Close()

	eng := db.NewEngine()
	defer eng.Close()

	dbPath := filepath.Join(t.TempDir(), "test.db")
	// Seed a table first via engine
	seedConn := &store.Connection{ID: "seed", Driver: store.DriverSQLite, DSN: dbPath, Mode: store.ModeReadWrite}
	if _, err := eng.Execute(ctx, seedConn, `CREATE TABLE users (id INTEGER PRIMARY KEY, name TEXT); INSERT INTO users VALUES (1, 'alice');`, db.QueryOptions{}); err != nil {
		t.Fatalf("seed db: %v", err)
	}

	secretDSN := "postgres://admin:super_secret_pw@db.internal:5432/prod"
	if _, err := st.Create(ctx, store.Connection{
		ID:          "prod-pg",
		Driver:      store.DriverPostgres,
		DSN:         secretDSN,
		Mode:        store.ModeReadOnly,
		Description: "prod readonly",
	}); err != nil {
		t.Fatalf("create pg conn: %v", err)
	}
	if _, err := st.Create(ctx, store.Connection{
		ID:          "local-db",
		Driver:      store.DriverSQLite,
		DSN:         dbPath,
		Mode:        store.ModeReadOnly,
		Description: "local sqlite",
	}); err != nil {
		t.Fatalf("create sqlite conn: %v", err)
	}

	srv := NewServer(st, eng, "test")

	// 1. list_connections must never leak DSN or password
	listRes, err := srv.handleListConnections(ctx, mcplib.CallToolRequest{})
	if err != nil {
		t.Fatalf("handleListConnections: %v", err)
	}
	listText := listRes.Content[0].(mcplib.TextContent).Text
	if strings.Contains(listText, "super_secret_pw") || strings.Contains(listText, "postgres://") || strings.Contains(listText, dbPath) {
		t.Fatalf("list_connections leaked DSN/credentials: %s", listText)
	}

	// 2. query on local-db
	qReq := mcplib.CallToolRequest{}
	qReq.Params.Arguments = map[string]any{
		"connection": "local-db",
		"sql":        "SELECT id, name FROM users",
	}
	qRes, err := srv.handleQuery(ctx, qReq)
	if err != nil {
		t.Fatalf("handleQuery: %v", err)
	}
	if qRes.IsError {
		t.Fatalf("handleQuery returned error: %+v", qRes)
	}
	var qPayload map[string]any
	if err := json.Unmarshal([]byte(qRes.Content[0].(mcplib.TextContent).Text), &qPayload); err != nil {
		t.Fatalf("unmarshal query result: %v", err)
	}
	if qPayload["row_count"] != float64(1) {
		t.Fatalf("expected row_count=1, got %v", qPayload["row_count"])
	}

	// 3. execute on readonly connection must return tool error
	eReq := mcplib.CallToolRequest{}
	eReq.Params.Arguments = map[string]any{
		"connection": "local-db",
		"sql":        "INSERT INTO users VALUES (2, 'bob')",
	}
	eRes, err := srv.handleExecute(ctx, eReq)
	if err != nil {
		t.Fatalf("handleExecute: %v", err)
	}
	if !eRes.IsError {
		t.Fatalf("expected execute on readonly connection to return tool error")
	}

	// 4. Switch to readwrite and execute
	if _, err := st.SetMode(ctx, "local-db", store.ModeReadWrite); err != nil {
		t.Fatalf("SetMode: %v", err)
	}
	eRes2, err := srv.handleExecute(ctx, eReq)
	if err != nil || eRes2.IsError {
		t.Fatalf("expected execute on readwrite to succeed, err=%v res=%+v", err, eRes2)
	}
}
