package db

import (
	"database/sql"
	"encoding/base64"
	"fmt"
	"time"
	"unicode/utf8"
)

// QueryResult holds the structured result of a SELECT or RETURNING query.
type QueryResult struct {
	Columns    []string `json:"columns"`
	Rows       [][]any  `json:"rows"`
	RowCount   int      `json:"row_count"`
	Truncated  bool     `json:"truncated"`
	DurationMs int64    `json:"duration_ms"`
}

// ExecuteResult holds the structured result of a write/DDL statement.
type ExecuteResult struct {
	RowsAffected int64    `json:"rows_affected,omitempty"`
	Columns      []string `json:"columns,omitempty"`
	Rows         [][]any  `json:"rows,omitempty"`
	RowCount     int      `json:"row_count,omitempty"`
	Truncated    bool     `json:"truncated,omitempty"`
	DurationMs   int64    `json:"duration_ms"`
}

// TestResult holds the result of a connection health check.
type TestResult struct {
	OK        bool   `json:"ok"`
	Version   string `json:"version,omitempty"`
	LatencyMs int64  `json:"latency_ms"`
	Error     string `json:"error,omitempty"`
}

func scanRows(rows *sql.Rows, maxRows int) (columns []string, data [][]any, truncated bool, err error) {
	columns, err = rows.Columns()
	if err != nil {
		return nil, nil, false, fmt.Errorf("read columns: %w", err)
	}
	if columns == nil {
		columns = []string{}
	}

	data = make([][]any, 0)
	colCount := len(columns)
	raw := make([]any, colCount)
	ptrs := make([]any, colCount)
	for i := range raw {
		ptrs[i] = &raw[i]
	}

	for rows.Next() {
		if len(data) >= maxRows {
			truncated = true
			break
		}
		if err := rows.Scan(ptrs...); err != nil {
			return nil, nil, false, fmt.Errorf("scan row: %w", err)
		}
		row := make([]any, colCount)
		for i, v := range raw {
			row[i] = normalizeCell(v)
		}
		data = append(data, row)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, false, fmt.Errorf("iterate rows: %w", err)
	}
	return columns, data, truncated, nil
}

func normalizeCell(v any) any {
	if v == nil {
		return nil
	}
	switch x := v.(type) {
	case []byte:
		if utf8.Valid(x) {
			return string(x)
		}
		return base64.StdEncoding.EncodeToString(x)
	case time.Time:
		return x.Format(time.RFC3339Nano)
	default:
		return x
	}
}
