package web

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wangxu-dev/sqlo/internal/db"
	"github.com/wangxu-dev/sqlo/internal/store"
)

func TestWebAPICRUDAndTestConnection(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatalf("Open store: %v", err)
	}
	defer st.Close()

	eng := db.NewEngine()
	defer eng.Close()

	srv := NewServer(st, eng, "dev", dir)
	h := srv.Handler()

	var req *http.Request
	var rec *httptest.ResponseRecorder

	// GET / and static assets
	for _, tc := range []struct {
		path string
		want string
	}{
		{"/", "<title>sqlo</title>"},
		{"/app.css", "--accent:"},
		{"/i18n.js", "I18N"},
		{"/app.js", "loadConnections"},
	} {
		req = httptest.NewRequest(http.MethodGet, tc.path, nil)
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tc.want) {
			t.Fatalf("GET %s unexpected: code=%d", tc.path, rec.Code)
		}
	}

	// POST /api/connections
	sqlitePath := filepath.Join(t.TempDir(), "web.db")
	body, _ := json.Marshal(map[string]any{
		"id":          "my-sqlite",
		"driver":      "sqlite",
		"dsn":         sqlitePath,
		"description": "web test db",
	})
	req = httptest.NewRequest(http.MethodPost, "/api/connections", bytes.NewReader(body))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST /api/connections code=%d body=%s", rec.Code, rec.Body.String())
	}

	// POST /api/connections/test by ID
	testBody, _ := json.Marshal(map[string]any{"id": "my-sqlite"})
	req = httptest.NewRequest(http.MethodPost, "/api/connections/test", bytes.NewReader(testBody))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST /api/connections/test code=%d", rec.Code)
	}
	var tr db.TestResult
	if err := json.Unmarshal(rec.Body.Bytes(), &tr); err != nil || !tr.OK {
		t.Fatalf("expected TestResult OK, got %s (%v)", rec.Body.String(), err)
	}

	// POST /api/connections/{id}/mode
	modeBody, _ := json.Marshal(map[string]any{"mode": "readwrite"})
	req = httptest.NewRequest(http.MethodPost, "/api/connections/my-sqlite/mode", bytes.NewReader(modeBody))
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("POST mode code=%d body=%s", rec.Code, rec.Body.String())
	}

	// DELETE /api/connections/{id}
	req = httptest.NewRequest(http.MethodDelete, "/api/connections/my-sqlite", nil)
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("DELETE code=%d", rec.Code)
	}
}
