// Copyright 2027 Menglingwei and contributors
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/plugin"
	"github.com/AgentInfraLabs/argo-workflows-agent-executor-plugin/internal/server"
)

func main() {
	if err := plugin.ValidateStartup(); err != nil {
		log.Fatalf("provider configuration: %v", err)
	}
	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = ":4357"
	}

	executor, err := plugin.NewExecutor()
	if err != nil {
		log.Fatalf("execution policy: %v", err)
	}
	srv := server.NewServer(addr, executor)

	go func() {
		if err := srv.Start(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	sig := <-quit
	executor.Close()
	log.Printf("received signal %v, shutting down...", sig)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Fatalf("shutdown error: %v", err)
	}
}
