package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

const (
	DriverPostgres = "postgres"
	DriverSQLite   = "sqlite"

	ModeReadOnly  = "readonly"
	ModeReadWrite = "readwrite"

	DefaultTimeoutSeconds = 30
	MinTimeoutSeconds     = 1
	MaxTimeoutSeconds     = 300

	DefaultMaxRows = 500
	MinMaxRows     = 1
	MaxMaxRows     = 5000
)

var (
	ErrNotFound = errors.New("connection not found")
	ErrConflict = errors.New("connection already exists")
	ErrInvalid  = errors.New("invalid connection")

	idPattern     = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$`)
	envVarPattern = regexp.MustCompile(`\$\{([A-Za-z_][A-Za-z0-9_]*)\}`)
	kvPassPattern = regexp.MustCompile(`(?i)(\bpassword\s*=\s*)([^\s]+)`)
)

// Connection represents a saved database connection configuration.
type Connection struct {
	ID             string `json:"id"`
	Driver         string `json:"driver"`
	DSN            string `json:"dsn,omitempty"`
	Mode           string `json:"mode"`
	Description    string `json:"description"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	MaxRows        int    `json:"max_rows"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
}

// Store persists Connection entries in a local SQLite database.
type Store struct {
	db     *sql.DB
	dbPath string
}

// Open initializes the SQLite config store under dataDir.
func Open(dataDir string) (*Store, error) {
	if strings.TrimSpace(dataDir) == "" {
		return nil, fmt.Errorf("%w: dataDir is required", ErrInvalid)
	}
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}

	dbPath := filepath.Join(dataDir, "sqlo.db")
	dsn := "file:" + filepath.ToSlash(dbPath) + "?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open store db: %w", err)
	}
	db.SetMaxOpenConns(1)

	if err := migrate(db); err != nil {
		_ = db.Close()
		return nil, err
	}
	_ = os.Chmod(dbPath, 0o600)

	return &Store{db: db, dbPath: dbPath}, nil
}

func migrate(db *sql.DB) error {
	const ddl = `
CREATE TABLE IF NOT EXISTS connections (
	id TEXT PRIMARY KEY,
	driver TEXT NOT NULL,
	dsn TEXT NOT NULL,
	mode TEXT NOT NULL DEFAULT 'readonly',
	description TEXT NOT NULL DEFAULT '',
	timeout_seconds INTEGER NOT NULL DEFAULT 30,
	max_rows INTEGER NOT NULL DEFAULT 500,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);`
	if _, err := db.Exec(ddl); err != nil {
		return fmt.Errorf("migrate store schema: %w", err)
	}
	return nil
}

// Close closes the underlying SQLite database handle.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// Path returns the path to the SQLite config file.
func (s *Store) Path() string {
	return s.dbPath
}

// List returns all saved connections ordered by ID.
func (s *Store) List(ctx context.Context) ([]Connection, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, driver, dsn, mode, description, timeout_seconds, max_rows, created_at, updated_at
		FROM connections
		ORDER BY id ASC`)
	if err != nil {
		return nil, fmt.Errorf("list connections: %w", err)
	}
	defer rows.Close()

	var list []Connection
	for rows.Next() {
		var c Connection
		if err := rows.Scan(&c.ID, &c.Driver, &c.DSN, &c.Mode, &c.Description, &c.TimeoutSeconds, &c.MaxRows, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, fmt.Errorf("scan connection: %w", err)
		}
		list = append(list, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate connections: %w", err)
	}
	if list == nil {
		list = []Connection{}
	}
	return list, nil
}

// Get retrieves a single connection by ID.
func (s *Store) Get(ctx context.Context, id string) (*Connection, error) {
	if err := validateID(id); err != nil {
		return nil, err
	}
	var c Connection
	err := s.db.QueryRowContext(ctx, `
		SELECT id, driver, dsn, mode, description, timeout_seconds, max_rows, created_at, updated_at
		FROM connections
		WHERE id = ?`, id).Scan(
		&c.ID, &c.Driver, &c.DSN, &c.Mode, &c.Description, &c.TimeoutSeconds, &c.MaxRows, &c.CreatedAt, &c.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	if err != nil {
		return nil, fmt.Errorf("get connection: %w", err)
	}
	return &c, nil
}

// Create inserts a new connection.
func (s *Store) Create(ctx context.Context, in Connection) (*Connection, error) {
	c, err := normalizeAndValidate(in, true)
	if err != nil {
		return nil, err
	}

	var exists int
	err = s.db.QueryRowContext(ctx, `SELECT 1 FROM connections WHERE id = ?`, c.ID).Scan(&exists)
	if err == nil {
		return nil, fmt.Errorf("%w: %s", ErrConflict, c.ID)
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, fmt.Errorf("check existing connection: %w", err)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	c.CreatedAt = now
	c.UpdatedAt = now

	_, err = s.db.ExecContext(ctx, `
		INSERT INTO connections (id, driver, dsn, mode, description, timeout_seconds, max_rows, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.Driver, c.DSN, c.Mode, c.Description, c.TimeoutSeconds, c.MaxRows, c.CreatedAt, c.UpdatedAt,
	)
	if err != nil {
		if isUniqueConstraintError(err) {
			return nil, fmt.Errorf("%w: %s", ErrConflict, c.ID)
		}
		return nil, fmt.Errorf("insert connection: %w", err)
	}
	return &c, nil
}

// Update modifies an existing connection. If patch.DSN is empty, the existing DSN is preserved.
func (s *Store) Update(ctx context.Context, id string, patch Connection) (*Connection, error) {
	existing, err := s.Get(ctx, id)
	if err != nil {
		return nil, err
	}

	merged := *existing
	if strings.TrimSpace(patch.Driver) != "" {
		merged.Driver = patch.Driver
	}
	if strings.TrimSpace(patch.DSN) != "" {
		merged.DSN = patch.DSN
	}
	if strings.TrimSpace(patch.Mode) != "" {
		merged.Mode = patch.Mode
	}
	if patch.Description != "" || patch.Driver != "" || patch.Mode != "" || patch.TimeoutSeconds != 0 || patch.MaxRows != 0 || patch.DSN != "" {
		merged.Description = patch.Description
	}
	if patch.TimeoutSeconds != 0 {
		merged.TimeoutSeconds = patch.TimeoutSeconds
	}
	if patch.MaxRows != 0 {
		merged.MaxRows = patch.MaxRows
	}
	merged.ID = existing.ID

	normalized, err := normalizeAndValidate(merged, true)
	if err != nil {
		return nil, err
	}
	normalized.CreatedAt = existing.CreatedAt
	normalized.UpdatedAt = time.Now().UTC().Format(time.RFC3339)

	res, err := s.db.ExecContext(ctx, `
		UPDATE connections
		SET driver = ?, dsn = ?, mode = ?, description = ?, timeout_seconds = ?, max_rows = ?, updated_at = ?
		WHERE id = ?`,
		normalized.Driver, normalized.DSN, normalized.Mode, normalized.Description,
		normalized.TimeoutSeconds, normalized.MaxRows, normalized.UpdatedAt, normalized.ID,
	)
	if err != nil {
		return nil, fmt.Errorf("update connection: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return &normalized, nil
}

// SetMode updates only the readonly/readwrite mode of a connection.
func (s *Store) SetMode(ctx context.Context, id, mode string) (*Connection, error) {
	if err := validateID(id); err != nil {
		return nil, err
	}
	mode = strings.ToLower(strings.TrimSpace(mode))
	if mode != ModeReadOnly && mode != ModeReadWrite {
		return nil, fmt.Errorf("%w: mode must be %q or %q", ErrInvalid, ModeReadOnly, ModeReadWrite)
	}

	now := time.Now().UTC().Format(time.RFC3339)
	res, err := s.db.ExecContext(ctx, `UPDATE connections SET mode = ?, updated_at = ? WHERE id = ?`, mode, now, id)
	if err != nil {
		return nil, fmt.Errorf("set mode: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return s.Get(ctx, id)
}

// Delete removes a connection by ID.
func (s *Store) Delete(ctx context.Context, id string) error {
	if err := validateID(id); err != nil {
		return err
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM connections WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete connection: %w", err)
	}
	affected, _ := res.RowsAffected()
	if affected == 0 {
		return fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return nil
}

func validateID(id string) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("%w: id must match ^[a-zA-Z0-9][a-zA-Z0-9._-]{0,63}$", ErrInvalid)
	}
	return nil
}

func normalizeAndValidate(c Connection, requireDSN bool) (Connection, error) {
	c.ID = strings.TrimSpace(c.ID)
	if err := validateID(c.ID); err != nil {
		return Connection{}, err
	}

	c.Driver = strings.ToLower(strings.TrimSpace(c.Driver))
	if c.Driver != DriverPostgres && c.Driver != DriverSQLite {
		return Connection{}, fmt.Errorf("%w: driver must be %q or %q", ErrInvalid, DriverPostgres, DriverSQLite)
	}

	c.DSN = strings.TrimSpace(c.DSN)
	if requireDSN && c.DSN == "" {
		return Connection{}, fmt.Errorf("%w: dsn is required", ErrInvalid)
	}

	c.Mode = strings.ToLower(strings.TrimSpace(c.Mode))
	if c.Mode == "" {
		c.Mode = ModeReadOnly
	}
	if c.Mode != ModeReadOnly && c.Mode != ModeReadWrite {
		return Connection{}, fmt.Errorf("%w: mode must be %q or %q", ErrInvalid, ModeReadOnly, ModeReadWrite)
	}

	c.Description = strings.TrimSpace(c.Description)

	if c.TimeoutSeconds <= 0 {
		c.TimeoutSeconds = DefaultTimeoutSeconds
	} else if c.TimeoutSeconds < MinTimeoutSeconds {
		c.TimeoutSeconds = MinTimeoutSeconds
	} else if c.TimeoutSeconds > MaxTimeoutSeconds {
		c.TimeoutSeconds = MaxTimeoutSeconds
	}

	if c.MaxRows <= 0 {
		c.MaxRows = DefaultMaxRows
	} else if c.MaxRows < MinMaxRows {
		c.MaxRows = MinMaxRows
	} else if c.MaxRows > MaxMaxRows {
		c.MaxRows = MaxMaxRows
	}

	return c, nil
}

func isUniqueConstraintError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") || strings.Contains(msg, "constraint failed")
}

// ExpandEnvVars expands only ${VAR_NAME} placeholders using os.LookupEnv.
// Literal $ characters (e.g. in passwords) outside ${...} are preserved untouched.
func ExpandEnvVars(s string) string {
	return envVarPattern.ReplaceAllStringFunc(s, func(match string) string {
		sub := envVarPattern.FindStringSubmatch(match)
		if len(sub) != 2 {
			return match
		}
		if val, ok := os.LookupEnv(sub[1]); ok {
			return val
		}
		return match
	})
}

// MaskDSN masks sensitive credentials in a DSN for safe display.
func MaskDSN(driver, rawDSN string) string {
	if strings.ToLower(strings.TrimSpace(driver)) == DriverSQLite {
		return rawDSN
	}

	if u, err := url.Parse(rawDSN); err == nil && u.Scheme != "" {
		if u.User != nil {
			if _, hasPass := u.User.Password(); hasPass {
				user := u.User.Username()
				// Rebuild URL manually to avoid url.URL escaping "***" or altering query
				u.User = url.UserPassword(user, "***")
				return strings.ReplaceAll(u.String(), ":%2A%2A%2A@", ":***@")
			}
		}
		return rawDSN
	}

	// Key-value style DSN (e.g. "host=localhost user=pg password=secret dbname=app")
	return kvPassPattern.ReplaceAllString(rawDSN, "${1}***")
}
