package db

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/wangxu-dev/sqlo/internal/store"
)

func setupTestSQLite(t *testing.T) (string, *Engine) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "app.db")
	eng := NewEngine()
	t.Cleanup(func() { _ = eng.Close() })

	rwConn := &store.Connection{
		ID:             "rw",
		Driver:         store.DriverSQLite,
		DSN:            dbPath,
		Mode:           store.ModeReadWrite,
		TimeoutSeconds: 10,
		MaxRows:        500,
	}
	if _, err := eng.Execute(context.Background(), rwConn, `CREATE TABLE items (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL)`, QueryOptions{}); err != nil {
		t.Fatalf("create table: %v", err)
	}
	if _, err := eng.Execute(context.Background(), rwConn, `INSERT INTO items (name) VALUES ('alpha'), ('beta'), ('gamma')`, QueryOptions{}); err != nil {
		t.Fatalf("seed rows: %v", err)
	}
	return dbPath, eng
}

func TestSQLiteEngineReadOnlyEnforcement(t *testing.T) {
	ctx := context.Background()
	dbPath, eng := setupTestSQLite(t)

	for _, mode := range []string{store.ModeReadOnly, store.ModeReadWrite} {
		conn := &store.Connection{
			ID:             "conn-" + mode,
			Driver:         store.DriverSQLite,
			DSN:            dbPath,
			Mode:           mode,
			TimeoutSeconds: 10,
			MaxRows:        500,
		}

		// SELECT and PRAGMA must succeed
		res, err := eng.Query(ctx, conn, `SELECT id, name FROM items ORDER BY id`, QueryOptions{})
		if err != nil {
			t.Fatalf("Query SELECT (%s): %v", mode, err)
		}
		if res.RowCount != 3 || len(res.Columns) != 2 {
			t.Fatalf("unexpected SELECT result (%s): %+v", mode, res)
		}

		pragmaRes, err := eng.Query(ctx, conn, `PRAGMA table_info(items)`, QueryOptions{})
		if err != nil {
			t.Fatalf("Query PRAGMA (%s): %v", mode, err)
		}
		if pragmaRes.RowCount != 2 {
			t.Fatalf("expected 2 columns in PRAGMA table_info, got %d", pragmaRes.RowCount)
		}

		// Writes and DDL must be rejected at SQLite engine level even on readwrite connection
		mutating := []string{
			`INSERT INTO items (name) VALUES ('evil')`,
			`UPDATE items SET name = 'hacked'`,
			`DELETE FROM items WHERE id = 1`,
			`CREATE TABLE evil (x INT)`,
		}
		for _, sqlText := range mutating {
			if _, err := eng.Query(ctx, conn, sqlText, QueryOptions{}); err == nil {
				t.Fatalf("expected Query(%q) on mode=%s to fail at SQLite engine level, but it succeeded", sqlText, mode)
			}
		}
	}
}

func TestSQLiteExecuteAndReturningAndTruncation(t *testing.T) {
	ctx := context.Background()
	dbPath, eng := setupTestSQLite(t)

	roConn := &store.Connection{
		ID:     "ro",
		Driver: store.DriverSQLite,
		DSN:    dbPath,
		Mode:   store.ModeReadOnly,
	}
	if _, err := eng.Execute(ctx, roConn, `INSERT INTO items (name) VALUES ('x')`, QueryOptions{}); err == nil {
		t.Fatal("expected Execute on readonly connection to fail")
	}

	rwConn := &store.Connection{
		ID:      "rw",
		Driver:  store.DriverSQLite,
		DSN:     dbPath,
		Mode:    store.ModeReadWrite,
		MaxRows: 2,
	}

	// Execute without RETURNING
	execRes, err := eng.Execute(ctx, rwConn, `UPDATE items SET name = 'alpha2' WHERE id = 1`, QueryOptions{})
	if err != nil {
		t.Fatalf("Execute UPDATE: %v", err)
	}
	if execRes.RowsAffected != 1 {
		t.Fatalf("expected RowsAffected=1, got %d", execRes.RowsAffected)
	}

	// Execute with RETURNING
	retRes, err := eng.Execute(ctx, rwConn, `INSERT INTO items (name) VALUES ('delta') RETURNING id, name`, QueryOptions{})
	if err != nil {
		t.Fatalf("Execute INSERT RETURNING: %v", err)
	}
	if retRes.RowCount != 1 || len(retRes.Columns) != 2 || retRes.Rows[0][1] != "delta" {
		t.Fatalf("unexpected RETURNING result: %+v", retRes)
	}

	// Truncation at MaxRows = 2 (currently 4 rows in table)
	qRes, err := eng.Query(ctx, rwConn, `SELECT id, name FROM items ORDER BY id`, QueryOptions{})
	if err != nil {
		t.Fatalf("Query truncation: %v", err)
	}
	if !qRes.Truncated || qRes.RowCount != 2 {
		t.Fatalf("expected Truncated=true and RowCount=2, got %+v", qRes)
	}

	// TestConnection
	tr := eng.TestConnection(ctx, roConn)
	if !tr.OK || tr.Version == "" {
		t.Fatalf("expected TestConnection OK with version, got %+v", tr)
	}
}
