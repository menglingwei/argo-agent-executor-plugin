// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"time"

	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/plugin"
)

// Executor is the interface the server delegates plugin execution to.
type Executor interface {
	Execute(ctx context.Context, args *plugin.ExecuteTemplateArgs) (*plugin.ExecuteTemplateReply, error)
}

// Server implements the Argo executor plugin HTTP API.
// It validates the Bearer token from /var/run/argo/token and
// handles POST /api/v1/template.execute per the official spec.
type Server struct {
	httpServer *http.Server
	executor   Executor
	token      string
}

// NewServer creates a Server listening on addr, backed by the given executor.
func NewServer(addr string, executor Executor) *Server {
	s := &Server{executor: executor}
	s.readToken()

	mux := http.NewServeMux()
	mux.HandleFunc("/api/v1/template.execute", s.handleTemplateExecute)
	mux.HandleFunc("/healthz", s.handleHealthz)

	s.httpServer = &http.Server{
		Addr:         addr,
		Handler:      mux,
		ReadTimeout:  10 * time.Second,
		WriteTimeout: 120 * time.Second,
	}
	return s
}

func (s *Server) readToken() {
	token, err := os.ReadFile("/var/run/argo/token")
	if err != nil {
		log.Printf("WARNING: /var/run/argo/token not readable (%v)", err)
		return
	}
	s.token = "Bearer " + string(bytes.TrimSpace(token))
}

// Start begins listening and blocks until the server stops.
func (s *Server) Start() error {
	if len(s.token) <= len("Bearer ") {
		return fmt.Errorf("agent requires Argo authentication")
	}
	log.Printf("agent-executor-plugin listening on %s", s.httpServer.Addr)
	return s.httpServer.ListenAndServe()
}

// Shutdown gracefully stops the server.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.httpServer.Shutdown(ctx)
}

func (s *Server) handleTemplateExecute(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		slog.Warn("template request rejected", "reason", "method_not_allowed", "status", 405)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}

	if s.token != "" && r.Header.Get("Authorization") != s.token {
		slog.Warn("template request rejected", "reason", "forbidden", "status", 403)
		w.WriteHeader(http.StatusForbidden)
		return
	}

	var args plugin.ExecuteTemplateArgs
	if err := json.NewDecoder(r.Body).Decode(&args); err != nil {
		slog.Error("template request rejected", "reason", "invalid_json", "type", fmt.Sprintf("%T", err))
		writeJSON(w, plugin.ExecuteTemplateReply{
			Node: plugin.NodeResult{Phase: plugin.PhaseError, Message: "invalid request: " + err.Error()},
		})
		return
	}

	if !args.Template.Matches() {
		writeJSON(w, plugin.ExecuteTemplateReply{})
		return
	}

	reply, err := s.executor.Execute(r.Context(), &args)
	if err != nil {
		args.Logger().Error("executor failed", "type", fmt.Sprintf("%T", err))
		writeJSON(w, plugin.ExecuteTemplateReply{
			Node: plugin.NodeResult{Phase: plugin.PhaseError, Message: err.Error()},
		})
		return
	}

	writeJSON(w, *reply)
}

func (s *Server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write([]byte("ok")); err != nil {
		slog.Warn("health response write failed", "type", fmt.Sprintf("%T", err))
	}
}

func writeJSON(w http.ResponseWriter, v interface{}) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Error("template response write failed", "type", fmt.Sprintf("%T", err))
	}
}
