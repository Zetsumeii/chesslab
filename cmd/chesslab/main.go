// Command chesslab runs the Chess Lab server.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Zetsumeii/chesslab/internal/api"
	"github.com/Zetsumeii/chesslab/internal/engine"
	"github.com/Zetsumeii/chesslab/internal/store"
	"github.com/Zetsumeii/chesslab/web"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "chesslab:", err)
		os.Exit(1)
	}
}

func run() error {
	configPath := flag.String("config", "config.toml", "path to the config file")
	flag.Parse()

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	cfg, found, err := loadConfig(*configPath)
	if err != nil {
		return err
	}
	if !found {
		log.Warn("config file not found, using defaults (copy config.example.toml to config.toml)", "path", *configPath)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	st, err := store.Open(ctx, cfg.Database.Path)
	if err != nil {
		return err
	}
	defer st.Close()

	engines := make([]*engine.Engine, 0, len(cfg.Engines))
	for _, d := range cfg.Engines {
		e := engine.New(d, log)
		engines = append(engines, e)
		defer e.Close()
		if d.Enabled {
			// Start enabled engines now so the first analysis is fast.
			go func() {
				if err := e.Warm(ctx); err != nil {
					log.Error("engine failed to start", "engine", d.ID, "path", d.Path, "err", err)
				}
			}()
		}
	}

	ui := web.Dist()
	if ui == nil {
		log.Info("frontend not embedded (dev build): use Vite at http://127.0.0.1:5173")
	}

	ln, err := net.Listen("tcp", cfg.Server.Addr)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	srv := &http.Server{
		Handler:           api.New(log, st, engines, ui),
		ReadHeaderTimeout: 5 * time.Second,
		// Request contexts end on shutdown, which also closes WebSockets
		// (Shutdown doesn't wait for hijacked connections).
		BaseContext: func(net.Listener) context.Context { return ctx },
	}
	log.Info("listening", "url", "http://"+ln.Addr().String(), "db", cfg.Database.Path, "engines", len(cfg.Engines))

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()

	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve: %w", err)
		}
		return nil
	case <-ctx.Done():
	}

	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	return nil
}
