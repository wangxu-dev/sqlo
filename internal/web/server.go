package web

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"strings"

	"github.com/wangxu-dev/sqlo/internal/db"
	"github.com/wangxu-dev/sqlo/internal/store"
)

//go:embed assets
var assetsFS embed.FS

// Server serves the minimal local Web UI and JSON API for managing connections.
type Server struct {
	store   *store.Store
	engine  *db.Engine
	version string
	dataDir string
	mux     *http.ServeMux
}

type connectionDTO struct {
	ID             string `json:"id"`
	Driver         string `json:"driver"`
	DSNMasked      string `json:"dsn_masked"`
	Mode           string `json:"mode"`
	Description    string `json:"description"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	MaxRows        int    `json:"max_rows"`
	CreatedAt      string `json:"created_at"`
	UpdatedAt      string `json:"updated_at"`
}

func toDTO(c store.Connection) connectionDTO {
	return connectionDTO{
		ID:             c.ID,
		Driver:         c.Driver,
		DSNMasked:      store.MaskDSN(c.Driver, c.DSN),
		Mode:           c.Mode,
		Description:    c.Description,
		TimeoutSeconds: c.TimeoutSeconds,
		MaxRows:        c.MaxRows,
		CreatedAt:      c.CreatedAt,
		UpdatedAt:      c.UpdatedAt,
	}
}

// NewServer creates a Web UI + API server.
func NewServer(st *store.Store, eng *db.Engine, version, dataDir string) *Server {
	s := &Server{
		store:   st,
		engine:  eng,
		version: version,
		dataDir: dataDir,
		mux:     http.NewServeMux(),
	}
	s.routes()
	return s
}

// Handler returns the http.Handler for the web server.
func (s *Server) Handler() http.Handler {
	return s.mux
}

func (s *Server) routes() {
	sub, err := fs.Sub(assetsFS, "assets")
	if err != nil {
		panic(err)
	}
	s.mux.Handle("GET /", http.FileServer(http.FS(sub)))
	s.mux.HandleFunc("GET /api/info", s.handleInfo)
	s.mux.HandleFunc("GET /api/connections", s.handleListConnections)
	s.mux.HandleFunc("POST /api/connections", s.handleCreateConnection)
	s.mux.HandleFunc("PUT /api/connections/{id}", s.handleUpdateConnection)
	s.mux.HandleFunc("DELETE /api/connections/{id}", s.handleDeleteConnection)
	s.mux.HandleFunc("POST /api/connections/{id}/mode", s.handleSetMode)
	s.mux.HandleFunc("POST /api/connections/test", s.handleTestConnection)
}

func (s *Server) handleInfo(w http.ResponseWriter, r *http.Request) {
	binPath, _ := os.Executable()
	writeJSON(w, http.StatusOK, map[string]any{
		"version":     s.version,
		"data_dir":    s.dataDir,
		"binary_path": binPath,
	})
}

func (s *Server) handleListConnections(w http.ResponseWriter, r *http.Request) {
	list, err := s.store.List(r.Context())
	if err != nil {
		writeStoreError(w, err)
		return
	}
	dtos := make([]connectionDTO, 0, len(list))
	for _, c := range list {
		dtos = append(dtos, toDTO(c))
	}
	writeJSON(w, http.StatusOK, map[string]any{"connections": dtos})
}

func (s *Server) handleCreateConnection(w http.ResponseWriter, r *http.Request) {
	var req store.Connection
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	created, err := s.store.Create(r.Context(), req)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toDTO(*created))
}

func (s *Server) handleUpdateConnection(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var req store.Connection
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	updated, err := s.store.Update(r.Context(), id, req)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	s.engine.Evict(id)
	writeJSON(w, http.StatusOK, toDTO(*updated))
}

func (s *Server) handleDeleteConnection(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if err := s.store.Delete(r.Context(), id); err != nil {
		writeStoreError(w, err)
		return
	}
	s.engine.Evict(id)
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleSetMode(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body struct {
		Mode string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	updated, err := s.store.SetMode(r.Context(), id, body.Mode)
	if err != nil {
		writeStoreError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toDTO(*updated))
}

func (s *Server) handleTestConnection(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID     string `json:"id"`
		Driver string `json:"driver"`
		DSN    string `json:"dsn"`
		Mode   string `json:"mode"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	var conn *store.Connection
	if strings.TrimSpace(body.ID) != "" && strings.TrimSpace(body.DSN) == "" {
		existing, err := s.store.Get(r.Context(), body.ID)
		if err != nil {
			writeStoreError(w, err)
			return
		}
		conn = existing
	} else {
		mode := strings.ToLower(strings.TrimSpace(body.Mode))
		if mode == "" {
			mode = store.ModeReadOnly
		}
		conn = &store.Connection{
			ID:     "test",
			Driver: strings.ToLower(strings.TrimSpace(body.Driver)),
			DSN:    strings.TrimSpace(body.DSN),
			Mode:   mode,
		}
	}

	res := s.engine.TestConnection(r.Context(), conn)
	writeJSON(w, http.StatusOK, res)
}

func writeStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, store.ErrConflict):
		writeError(w, http.StatusConflict, err.Error())
	case errors.Is(err, store.ErrInvalid):
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
