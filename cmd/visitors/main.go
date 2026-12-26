// Command visitors serves the weekly GoAccess reports behind a Portiko sign-in.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/brennanMKE/Visitors/internal/access"
	"github.com/brennanMKE/Visitors/internal/auth"
	"github.com/brennanMKE/Visitors/internal/config"
	"github.com/brennanMKE/Visitors/internal/reports"
	"github.com/brennanMKE/Visitors/internal/server"
	"github.com/brennanMKE/Visitors/web"
)

// version is set at build time: -ldflags "-X main.version=…".
var version = "dev"

func main() {
	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	if err := run(log); err != nil {
		log.Error("visitors stopped", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}
	log.Info("starting visitors", "version", version, "config", cfg.String())

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	var acc *access.Store
	if cfg.StateDir != "" {
		if acc, err = access.Open(filepath.Join(cfg.StateDir, "access.json")); err != nil {
			return err
		}
	}

	a := auth.New(cfg, log)
	a.Start(ctx)

	srv := &http.Server{
		Addr: cfg.Addr,
		Handler: (&server.Server{
			Guard:    a,
			OwnerSub: cfg.OwnerSub,
			Access:   acc,
			BaseURL:  cfg.BaseURL,
			IssuerHost: func() string {
				u, _ := url.Parse(cfg.Issuer) // validated by config
				return u.Host
			}(),
			Reports: reports.New(cfg.ReportsDir),
			Web:     web.Dist(),
			Log:     log,
		}).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.ListenAndServe() }()
	log.Info("listening", "addr", cfg.Addr)

	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdown); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
