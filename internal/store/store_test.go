package store

import (
	"context"
	"errors"
	"sync"
	"testing"
)

func TestStoreCRUDAndValidation(t *testing.T) {
	ctx := context.Background()
	st, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	// Invalid ID
	if _, err := st.Create(ctx, Connection{ID: "bad id!", Driver: DriverSQLite, DSN: ":memory:"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("expected ErrInvalid for bad id, got %v", err)
	}

	// Create with clamping and default mode
	created, err := st.Create(ctx, Connection{
		ID:             "local-sqlite",
		Driver:         DriverSQLite,
		DSN:            "/tmp/test.db",
		Description:    "test db",
		TimeoutSeconds: 999,
		MaxRows:        99999,
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if created.Mode != ModeReadOnly {
		t.Fatalf("expected default mode %q, got %q", ModeReadOnly, created.Mode)
	}
	if created.TimeoutSeconds != MaxTimeoutSeconds {
		t.Fatalf("expected clamped timeout %d, got %d", MaxTimeoutSeconds, created.TimeoutSeconds)
	}
	if created.MaxRows != MaxMaxRows {
		t.Fatalf("expected clamped max_rows %d, got %d", MaxMaxRows, created.MaxRows)
	}

	// Conflict on duplicate ID
	if _, err := st.Create(ctx, Connection{ID: "local-sqlite", Driver: DriverSQLite, DSN: ":memory:"}); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict, got %v", err)
	}

	// Update preserving DSN when patch.DSN is empty
	updated, err := st.Update(ctx, "local-sqlite", Connection{
		Description:    "updated desc",
		TimeoutSeconds: 15,
	})
	if err != nil {
		t.Fatalf("Update: %v", err)
	}
	if updated.DSN != "/tmp/test.db" {
		t.Fatalf("expected DSN to be preserved, got %q", updated.DSN)
	}
	if updated.Description != "updated desc" || updated.TimeoutSeconds != 15 {
		t.Fatalf("unexpected updated fields: %+v", updated)
	}

	// SetMode
	rw, err := st.SetMode(ctx, "local-sqlite", ModeReadWrite)
	if err != nil {
		t.Fatalf("SetMode: %v", err)
	}
	if rw.Mode != ModeReadWrite {
		t.Fatalf("expected mode %q, got %q", ModeReadWrite, rw.Mode)
	}

	// List
	list, err := st.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 || list[0].ID != "local-sqlite" {
		t.Fatalf("unexpected list: %+v", list)
	}

	// Delete
	if err := st.Delete(ctx, "local-sqlite"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := st.Get(ctx, "local-sqlite"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound after delete, got %v", err)
	}
}

func TestWALConcurrencyAcrossStores(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	s1, err := Open(dir)
	if err != nil {
		t.Fatalf("Open s1: %v", err)
	}
	defer s1.Close()

	s2, err := Open(dir)
	if err != nil {
		t.Fatalf("Open s2: %v", err)
	}
	defer s2.Close()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			_, _ = s1.Create(ctx, Connection{
				ID:     "s1-" + string(rune('a'+i)),
				Driver: DriverSQLite,
				DSN:    ":memory:",
			})
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 10; i++ {
			_, _ = s2.Create(ctx, Connection{
				ID:     "s2-" + string(rune('a'+i)),
				Driver: DriverSQLite,
				DSN:    ":memory:",
			})
		}
	}()
	wg.Wait()

	list, err := s1.List(ctx)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 20 {
		t.Fatalf("expected 20 connections across concurrent stores, got %d", len(list))
	}
}

func TestExpandEnvVars(t *testing.T) {
	t.Setenv("SQLO_TEST_PASS", "real_secret")
	raw := "postgres://user:${SQLO_TEST_PASS}$literal@localhost:5432/db?pass=$keepme&x=${UNSET_VAR}"
	got := ExpandEnvVars(raw)
	want := "postgres://user:real_secret$literal@localhost:5432/db?pass=$keepme&x=${UNSET_VAR}"
	if got != want {
		t.Fatalf("ExpandEnvVars:\ngot:  %s\nwant: %s", got, want)
	}
}

func TestMaskDSN(t *testing.T) {
	cases := []struct {
		driver string
		dsn    string
		want   string
	}{
		{DriverSQLite, "/tmp/my.db", "/tmp/my.db"},
		{DriverPostgres, "postgres://alice:s3cr3t@localhost:5432/mydb?sslmode=disable", "postgres://alice:***@localhost:5432/mydb?sslmode=disable"},
		{DriverPostgres, "postgres://alice@localhost:5432/mydb", "postgres://alice@localhost:5432/mydb"},
		{DriverPostgres, "host=localhost user=alice password=secret dbname=mydb", "host=localhost user=alice password=*** dbname=mydb"},
	}
	for _, tc := range cases {
		got := MaskDSN(tc.driver, tc.dsn)
		if got != tc.want {
			t.Errorf("MaskDSN(%q, %q) = %q, want %q", tc.driver, tc.dsn, got, tc.want)
		}
	}
}
