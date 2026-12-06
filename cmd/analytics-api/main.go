package main

import (
	"context"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/ranajahanzaib/global-network-latency/internal/analyticsapi"
)

func main() {
	defaultDataDir := os.Getenv("OBSERVATORY_DATA_DIR")
	if defaultDataDir == "" {
		defaultDataDir = "data"
	}
	dataDir := flag.String("data", defaultDataDir, "Directory containing local normalized data and analysis artifacts")
	address := flag.String("listen", "127.0.0.1:8787", "HTTP listen address (defaults to loopback)")
	flag.Parse()

	server := &http.Server{
		Addr:              *address,
		Handler:           analyticsapi.New(*dataDir),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	shutdown := make(chan os.Signal, 1)
	signal.Notify(shutdown, os.Interrupt, syscall.SIGTERM)
	go func() {
		<-shutdown
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	}()

	slog.Info("starting local analytics API", "address", *address, "data_dir", *dataDir)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		slog.Error("analytics API stopped", "error", err)
		os.Exit(1)
	}
}
