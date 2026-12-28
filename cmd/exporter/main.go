package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/LukeEvansTech/shelly-prometheus-exporter/config"
	"github.com/LukeEvansTech/shelly-prometheus-exporter/metrics"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func main() {
	cfgPath, err := config.ParseFlags()
	if err != nil {
		log.Fatal("Error parsing config path:", slog.Any("error", err))
	}
	cfg, err := config.NewConfig(cfgPath)
	if err != nil {
		log.Fatal("Error loading config:", slog.Any("error", err))
	}

	// Configure slog based on the debug flag
	var logger *slog.Logger
	if cfg.Debug {
		logger = slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug}))
	} else {
		logger = slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	}

	slog.SetDefault(logger)

	// Register custom metrics
	metrics.Register(cfg)

	// Expose endpoints
	http.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		if _, err := w.Write([]byte(`<html>
             <head><title>Shelly Exporter</title></head>
             <body>
             <h1>Shelly Exporter</h1>
             <p><a href=/metrics>Metrics</a></p>
             </body>
             </html>`)); err != nil {
			logger.Error("Error writing index response", slog.Any("error", err))
		}
	})
	http.Handle("/metrics", promhttp.Handler())
	http.HandleFunc("/health", healthHandler)

	// gosec G114: http.ListenAndServe cannot set timeouts, leaving the
	// exporter open to Slowloris-style header stalls. ReadHeaderTimeout is
	// the one that closes that hole; the rest are deliberately generous so
	// ordinary Prometheus scrapes are unaffected.
	srv := &http.Server{
		Addr:              cfg.ListenAddress,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	// SIGTERM is how a container runtime asks for a stop: finish the scrapes in
	// progress and exit 0, so that only a real failure looks like one.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	logger.Info("Starting Prometheus exporter", slog.String("address", cfg.ListenAddress))
	err = serve(ctx, srv, shutdownTimeout)
	stop()
	if err != nil {
		logger.Error("HTTP server failed", slog.Any("error", err))
		os.Exit(1)
	}
	logger.Info("Prometheus exporter stopped")
}

// shutdownTimeout is how long an intentional stop waits for open requests.
const shutdownTimeout = 5 * time.Second

// serve runs srv until ctx ends, which is an intentional stop and returns nil,
// even when requests are still open after grace and are cut off. It returns an
// error when srv cannot listen or stops on its own.
func serve(ctx context.Context, srv *http.Server, grace time.Duration) error {
	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()

	select {
	case err := <-failed:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), grace)
		defer cancel()
		err := srv.Shutdown(shutdownCtx)
		if errors.Is(err, context.DeadlineExceeded) {
			slog.Warn("Closing requests that are still open")
			return srv.Close()
		}
		return err
	}
}

func healthHandler(w http.ResponseWriter, _ *http.Request) {
	// Check the health of the server and return a status code accordingly
	if serverIsHealthy() {
		w.WriteHeader(http.StatusOK)
		if _, err := fmt.Fprint(w, "Server is healthy"); err != nil {
			slog.Error("Error writing health response", slog.Any("error", err))
		}
	} else {
		w.WriteHeader(http.StatusInternalServerError)
		if _, err := fmt.Fprint(w, "Server is not healthy"); err != nil {
			slog.Error("Error writing health response", slog.Any("error", err))
		}
	}
}

func serverIsHealthy() bool {
	// Check the health of the server and return true or false accordingly
	// For example, check if the server can connect to the database
	return true
}
