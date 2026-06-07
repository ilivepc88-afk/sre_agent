package server

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"sre_agent/internal/common"
	"sre_agent/internal/config"
)

type Server struct {
	cfg   *config.ServerConfig
	store *Store
}

func New(cfg *config.ServerConfig) *Server {
	return &Server{cfg: cfg, store: NewStore(cfg.Storage.MaxMetrics)}
}

func (s *Server) Run(ctx context.Context) error {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /metrics", s.handleMetrics)
	mux.HandleFunc("POST /api/v1/agents/register", s.withAuth(s.handleRegister))
	mux.HandleFunc("POST /api/v1/agents/heartbeat", s.withAuth(s.handleHeartbeat))
	mux.HandleFunc("POST /api/v1/metrics/report", s.withAuth(s.handleReport))
	mux.HandleFunc("GET /api/v1/query/linux/latest", s.withAuth(s.handleLatestLinux))
	mux.HandleFunc("GET /api/v1/query/linux/top-cpu", s.withAuth(s.handleTopCPU))
	mux.HandleFunc("POST /api/v1/ai/query", s.withAuth(s.handleAIQuery))

	httpServer := &http.Server{
		Addr:              s.cfg.Listen,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		slog.Info("server listening", "addr", s.cfg.Listen)
		errCh <- httpServer.ListenAndServe()
	}()

	select {
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		return httpServer.Shutdown(shutdownCtx)
	case err := <-errCh:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	common.WriteOK(w, map[string]any{"status": "ok", "time": time.Now()})
}

func (s *Server) handleMetrics(w http.ResponseWriter, r *http.Request) {
	stats := s.store.Stats()
	w.Header().Set("Content-Type", "text/plain; version=0.0.4")
	for key, value := range stats {
		_, _ = fmt.Fprintf(w, "aiops_server_%s %v\n", key, value)
	}
}

func (s *Server) handleRegister(w http.ResponseWriter, r *http.Request) {
	var req common.AgentRegisterRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.AgentID == "" {
		common.WriteError(w, http.StatusBadRequest, "agent_id is required")
		return
	}
	s.store.Register(req)
	common.WriteOK(w, map[string]any{"agent_id": req.AgentID, "config_version": "local-dev"})
}

func (s *Server) handleHeartbeat(w http.ResponseWriter, r *http.Request) {
	var req common.AgentHeartbeatRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.AgentID == "" {
		common.WriteError(w, http.StatusBadRequest, "agent_id is required")
		return
	}
	s.store.Heartbeat(req)
	common.WriteOK(w, map[string]any{"received": true})
}

func (s *Server) handleReport(w http.ResponseWriter, r *http.Request) {
	var req common.MetricReportRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	if req.AgentID == "" || len(req.Metrics) == 0 {
		common.WriteError(w, http.StatusBadRequest, "agent_id and metrics are required")
		return
	}
	count := s.store.AddReport(req)
	common.WriteOK(w, map[string]any{"received": count})
}

func (s *Server) handleLatestLinux(w http.ResponseWriter, r *http.Request) {
	host := r.URL.Query().Get("host")
	common.WriteOK(w, map[string]any{"items": s.store.LatestLinux(host)})
}

func (s *Server) handleTopCPU(w http.ResponseWriter, r *http.Request) {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	minutes, _ := strconv.Atoi(r.URL.Query().Get("minutes"))
	if minutes <= 0 {
		minutes = 60
	}
	since := time.Now().Add(-time.Duration(minutes) * time.Minute)
	common.WriteOK(w, map[string]any{"items": s.store.TopCPU(since, limit)})
}

func (s *Server) withAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" {
			token = r.Header.Get("X-Auth-Token")
		}
		if token != s.cfg.AuthToken {
			common.WriteError(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		next(w, r)
	}
}

func decodeJSON(w http.ResponseWriter, r *http.Request, target any) bool {
	body := r.Body
	if strings.EqualFold(r.Header.Get("Content-Encoding"), "gzip") {
		gz, err := gzip.NewReader(r.Body)
		if err != nil {
			common.WriteError(w, http.StatusBadRequest, "invalid gzip body")
			return false
		}
		defer gz.Close()
		body = gz
	}
	defer r.Body.Close()
	decoder := json.NewDecoder(body)
	if err := decoder.Decode(target); err != nil {
		common.WriteError(w, http.StatusBadRequest, "invalid json: "+err.Error())
		return false
	}
	return true
}
