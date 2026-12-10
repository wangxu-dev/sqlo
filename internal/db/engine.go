package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	_ "modernc.org/sqlite"

	"github.com/wangxu-dev/sqlo/internal/store"
)

var returningPattern = regexp.MustCompile(`(?i)\breturning\b`)

// QueryOptions overrides per-call limits.
type QueryOptions struct {
	MaxRows        int
	TimeoutSeconds int
}

type poolKey struct {
	id          string
	driver      string
	resolvedDSN string
	readOnly    bool
}

// Engine manages database connection pools and enforces engine-level read-only guarantees.
type Engine struct {
	mu    sync.Mutex
	pools map[poolKey]*sql.DB
}

// NewEngine creates a new Engine.
func NewEngine() *Engine {
	return &Engine{
		pools: make(map[poolKey]*sql.DB),
	}
}

// Close closes all cached database connection pools.
func (e *Engine) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()

	var firstErr error
	for k, pool := range e.pools {
		if err := pool.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
		delete(e.pools, k)
	}
	return firstErr
}

// Evict closes and removes all cached pools for a connection ID.
func (e *Engine) Evict(id string) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for k, pool := range e.pools {
		if k.id == id {
			_ = pool.Close()
			delete(e.pools, k)
		}
	}
}

// Query executes a read-only SQL query enforced by the database engine.
func (e *Engine) Query(ctx context.Context, conn *store.Connection, sqlText string, opts QueryOptions) (*QueryResult, error) {
	if strings.TrimSpace(sqlText) == "" {
		return nil, errors.New("sql is required")
	}

	timeout := effectiveTimeout(conn, opts.TimeoutSeconds)
	maxRows := effectiveMaxRows(conn, opts.MaxRows)

	pool, err := e.getPool(conn, true)
	if err != nil {
		return nil, err
	}

	qctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	var rows *sql.Rows
	var cleanup func()

	if conn.Driver == store.DriverPostgres {
		tx, err := pool.BeginTx(qctx, &sql.TxOptions{ReadOnly: true})
		if err != nil {
			return nil, fmt.Errorf("begin read-only transaction: %w", err)
		}
		cleanup = func() { _ = tx.Rollback() }
		rows, err = tx.QueryContext(qctx, sqlText)
		if err != nil {
			cleanup()
			return nil, fmt.Errorf("query failed: %w", err)
		}
	} else {
		rows, err = pool.QueryContext(qctx, sqlText)
		if err != nil {
			return nil, fmt.Errorf("query failed: %w", err)
		}
		cleanup = func() {}
	}
	defer func() {
		_ = rows.Close()
		cleanup()
	}()

	cols, data, truncated, err := scanRows(rows, maxRows)
	if err != nil {
		return nil, err
	}

	return &QueryResult{
		Columns:    cols,
		Rows:       data,
		RowCount:   len(data),
		Truncated:  truncated,
		DurationMs: time.Since(start).Milliseconds(),
	}, nil
}

// Execute runs a write or DDL SQL statement on a readwrite connection.
func (e *Engine) Execute(ctx context.Context, conn *store.Connection, sqlText string, opts QueryOptions) (*ExecuteResult, error) {
	if strings.TrimSpace(sqlText) == "" {
		return nil, errors.New("sql is required")
	}
	if conn.Mode != store.ModeReadWrite {
		return nil, fmt.Errorf("connection %q is in %s mode; switch it to %s in `sqlo web` to allow execute", conn.ID, conn.Mode, store.ModeReadWrite)
	}

	timeout := effectiveTimeout(conn, opts.TimeoutSeconds)
	maxRows := effectiveMaxRows(conn, opts.MaxRows)

	pool, err := e.getPool(conn, false)
	if err != nil {
		return nil, err
	}

	ectx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	if returningPattern.MatchString(sqlText) {
		rows, err := pool.QueryContext(ectx, sqlText)
		if err != nil {
			return nil, fmt.Errorf("execute failed: %w", err)
		}
		defer rows.Close()

		cols, data, truncated, err := scanRows(rows, maxRows)
		if err != nil {
			return nil, err
		}
		return &ExecuteResult{
			Columns:    cols,
			Rows:       data,
			RowCount:   len(data),
			Truncated:  truncated,
			DurationMs: time.Since(start).Milliseconds(),
		}, nil
	}

	res, err := pool.ExecContext(ectx, sqlText)
	if err != nil {
		return nil, fmt.Errorf("execute failed: %w", err)
	}
	affected, _ := res.RowsAffected()
	return &ExecuteResult{
		RowsAffected: affected,
		DurationMs:   time.Since(start).Milliseconds(),
	}, nil
}

// TestConnection opens a short-lived connection, pings it, and queries the server version.
func (e *Engine) TestConnection(ctx context.Context, conn *store.Connection) TestResult {
	start := time.Now()
	tctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	resolved := store.ExpandEnvVars(conn.DSN)
	readOnly := conn.Mode != store.ModeReadWrite
	handle, err := openHandle(conn.Driver, resolved, readOnly)
	if err != nil {
		return TestResult{OK: false, LatencyMs: time.Since(start).Milliseconds(), Error: err.Error()}
	}
	defer handle.Close()

	if err := handle.PingContext(tctx); err != nil {
		return TestResult{OK: false, LatencyMs: time.Since(start).Milliseconds(), Error: err.Error()}
	}

	var versionQuery string
	switch conn.Driver {
	case store.DriverPostgres:
		versionQuery = "SELECT version()"
	case store.DriverSQLite:
		versionQuery = "SELECT sqlite_version()"
	}

	var ver string
	if versionQuery != "" {
		_ = handle.QueryRowContext(tctx, versionQuery).Scan(&ver)
	}

	return TestResult{
		OK:        true,
		Version:   ver,
		LatencyMs: time.Since(start).Milliseconds(),
	}
}

func (e *Engine) getPool(conn *store.Connection, readOnly bool) (*sql.DB, error) {
	resolved := store.ExpandEnvVars(conn.DSN)
	key := poolKey{
		id:          conn.ID,
		driver:      conn.Driver,
		resolvedDSN: resolved,
		readOnly:    readOnly,
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if pool, ok := e.pools[key]; ok {
		return pool, nil
	}

	// Evict stale pools for this connection if DSN or driver changed.
	for existingKey, existingPool := range e.pools {
		if existingKey.id == conn.ID && (existingKey.resolvedDSN != resolved || existingKey.driver != conn.Driver) {
			_ = existingPool.Close()
			delete(e.pools, existingKey)
		}
	}

	pool, err := openHandle(conn.Driver, resolved, readOnly)
	if err != nil {
		return nil, err
	}
	e.pools[key] = pool
	return pool, nil
}

func openHandle(driver, resolvedDSN string, readOnly bool) (*sql.DB, error) {
	switch driver {
	case store.DriverPostgres:
		cfg, err := pgx.ParseConfig(resolvedDSN)
		if err != nil {
			return nil, fmt.Errorf("parse postgres dsn: %w", err)
		}
		if readOnly {
			if cfg.RuntimeParams == nil {
				cfg.RuntimeParams = make(map[string]string)
			}
			cfg.RuntimeParams["default_transaction_read_only"] = "on"
		}
		db := stdlib.OpenDB(*cfg)
		db.SetMaxOpenConns(4)
		db.SetConnMaxIdleTime(2 * time.Minute)
		return db, nil

	case store.DriverSQLite:
		uri, err := normalizeSQLiteDSN(resolvedDSN, readOnly)
		if err != nil {
			return nil, fmt.Errorf("parse sqlite dsn: %w", err)
		}
		db, err := sql.Open("sqlite", uri)
		if err != nil {
			return nil, fmt.Errorf("open sqlite: %w", err)
		}
		db.SetMaxOpenConns(1)
		db.SetConnMaxIdleTime(2 * time.Minute)
		return db, nil

	default:
		return nil, fmt.Errorf("unsupported driver %q", driver)
	}
}

func normalizeSQLiteDSN(raw string, readOnly bool) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("empty sqlite dsn")
	}

	var base string
	var query url.Values

	if s == ":memory:" {
		base = "file::memory:"
		query = url.Values{}
	} else if strings.HasPrefix(s, "sqlite://") {
		rest := strings.TrimPrefix(s, "sqlite://")
		if idx := strings.Index(rest, "?"); idx >= 0 {
			var err error
			query, err = url.ParseQuery(rest[idx+1:])
			if err != nil {
				return "", err
			}
			rest = rest[:idx]
		} else {
			query = url.Values{}
		}
		if rest == ":memory:" {
			base = "file::memory:"
		} else {
			base = "file:" + filepath.ToSlash(rest)
		}
	} else if strings.HasPrefix(s, "file:") {
		if idx := strings.Index(s, "?"); idx >= 0 {
			var err error
			query, err = url.ParseQuery(s[idx+1:])
			if err != nil {
				return "", err
			}
			base = s[:idx]
		} else {
			base = s
			query = url.Values{}
		}
	} else {
		if idx := strings.Index(s, "?"); idx >= 0 {
			var err error
			query, err = url.ParseQuery(s[idx+1:])
			if err != nil {
				return "", err
			}
			s = s[:idx]
		} else {
			query = url.Values{}
		}
		base = "file:" + filepath.ToSlash(s)
	}

	// Build query string preserving existing params and enforcing pragmas.
	pragmas := query["_pragma"]
	query.Del("_pragma")
	hasBusy := false
	hasQueryOnly := false
	for _, p := range pragmas {
		low := strings.ToLower(p)
		if strings.HasPrefix(low, "busy_timeout") {
			hasBusy = true
		}
		if strings.HasPrefix(low, "query_only") {
			hasQueryOnly = true
		}
	}
	if !hasBusy {
		pragmas = append(pragmas, "busy_timeout(5000)")
	}
	if readOnly && !hasQueryOnly {
		pragmas = append(pragmas, "query_only(1)")
	}
	for _, p := range pragmas {
		query.Add("_pragma", p)
	}

	encoded := query.Encode()
	if encoded == "" {
		return base, nil
	}
	return base + "?" + encoded, nil
}

func effectiveTimeout(conn *store.Connection, override int) time.Duration {
	sec := conn.TimeoutSeconds
	if override > 0 {
		sec = override
	}
	if sec <= 0 {
		sec = store.DefaultTimeoutSeconds
	}
	if sec > store.MaxTimeoutSeconds {
		sec = store.MaxTimeoutSeconds
	}
	return time.Duration(sec) * time.Second
}

func effectiveMaxRows(conn *store.Connection, override int) int {
	n := conn.MaxRows
	if override > 0 {
		n = override
	}
	if n <= 0 {
		n = store.DefaultMaxRows
	}
	if n > store.MaxMaxRows {
		n = store.MaxMaxRows
	}
	return n
}
