package main

import (
	"context"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/menglingwei/argo-agent-executor-plugin/internal/ai"
	"github.com/menglingwei/argo-agent-executor-plugin/internal/plugin"
	"github.com/menglingwei/argo-agent-executor-plugin/internal/server"
)

func main() {
	addr := os.Getenv("LISTEN_ADDR")
	if addr == "" {
		addr = ":4357"
	}

	defaultProvider := resolveDefaultProvider()

	executor := plugin.NewExecutor(defaultProvider)
	srv := server.NewServer(addr, executor)

	go func() {
		if err := srv.Start(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()

	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	sig := <-quit
	log.Printf("received signal %v, shutting down...", sig)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Fatalf("shutdown error: %v", err)
	}
}

// resolveDefaultProvider creates the default provider from AI_DEFAULT_PROVIDER
// env var. Falls back to mock provider.
func resolveDefaultProvider() ai.Provider {
	name := os.Getenv("AI_DEFAULT_PROVIDER")
	if name == "" {
		log.Println("WARNING: AI_DEFAULT_PROVIDER not set — only mock/echo mode will work")
		return ai.NewMockProvider("echo")
	}

	upper := strings.ToUpper(name)
	key := os.Getenv("AI_" + upper + "_API_KEY")
	if key == "" {
		log.Printf("WARNING: AI_%s_API_KEY not set — only mock/echo mode will work", upper)
		return ai.NewMockProvider("echo")
	}

	baseURL := os.Getenv("AI_" + upper + "_BASE_URL")
	if baseURL == "" {
		baseURL = ai.DefaultBaseURL(name)
	}

	log.Printf("default provider: %s baseURL=%s", name, baseURL)
	return ai.NewProvider(ai.ProviderConfig{
		Name:    name,
		BaseURL: baseURL,
		APIKey:  key,
	})
}
