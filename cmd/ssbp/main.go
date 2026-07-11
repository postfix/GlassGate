// Command ssbp is the GlassGate server-side browser proxy. It is the
// composition root: it loads config, builds the logger, wires the session
// manager and HTTP/WebSocket server, and runs until a signal arrives.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/postfix/GlassGate/internal/config"
	applog "github.com/postfix/GlassGate/internal/log"
	"github.com/postfix/GlassGate/internal/persistence"
	"github.com/postfix/GlassGate/internal/server"
	"github.com/postfix/GlassGate/internal/session"
)

const shutdownTimeout = 5 * time.Second

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "ssbp:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cfg, err := config.Load(args)
	if err != nil {
		return err
	}

	logger := applog.New(slog.LevelInfo)

	mgr := session.New(cfg, logger)

	// Session persistence (v3.0, Phase 18): build the encrypted SQLite store ONLY
	// when a key is resolvable out-of-band. No key -> persistence OFF (the default
	// ephemeral posture). A configured-but-invalid key, or a store that fails to
	// open, FAILS CLOSED: log loudly and run WITHOUT persistence — never a
	// plaintext write, never a crash (PSEC-02).
	if key, err := persistence.ResolveKey(cfg.Persistence.KeyFile); err != nil {
		logger.Error("persistence key invalid; running WITHOUT persistence (fail-closed)", slog.String("err", err.Error()))
	} else if key != nil {
		store, err := persistence.NewSQLiteStore(cfg.Persistence.DBPath, key, time.Duration(cfg.Persistence.TTL), cfg.Persistence.MaxStates)
		if err != nil {
			logger.Error("persistence store init failed; running WITHOUT persistence (fail-closed)", slog.String("err", err.Error()))
		} else {
			mgr.SetStore(store)
			defer func() { _ = store.Close() }()
			logger.Info("session persistence ENABLED", slog.String("db_path", cfg.Persistence.DBPath))
		}
	}
	srv := server.New(cfg, mgr, logger)

	httpServer := &http.Server{
		Addr:              cfg.Server.ListenAddr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	logger.Info("GlassGate starting", slog.String("listen_addr", cfg.Server.ListenAddr))
	if cfg.Insecure {
		logger.Warn("INSECURE DOM-ONLY KIOSK PROFILE active (--insecure): pixel fallback DISABLED — NO-GO content (canvas/WebGL/video/closed-shadow) renders DEGRADED and never fails safe to pixels, the DOM reconstruction surface is engaged for ALL content, and an over-cap (>8 MiB) DOM is dropped/unrendered. Use ONLY on a trusted, non-hostile deployment.",
			slog.String("transport", cfg.Streaming.Transport),
			slog.String("isolation", cfg.Browser.Isolation))
	}

	errCh := make(chan error, 1)
	go func() {
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return fmt.Errorf("http server: %w", err)
	case <-ctx.Done():
		logger.Info("GlassGate shutting down")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		// FIX-01 (D6.0-4): close every live session BEFORE stopping the sweeper, so
		// no per-session Chromium is orphaned on exit. Under --isolation process each
		// session owns a dedicated browser process that only Manager.Close reaps;
		// mgr.Shutdown (just below) stops the sweeper that would otherwise reap idle
		// sessions and tears down only the SHARED process. Order matters: close
		// sessions (dispose contexts / kill per-session processes) THEN Shutdown.
		if n := mgr.CloseAll(); n > 0 {
			logger.Info("closed live sessions on shutdown", slog.Int("count", n))
		}
		// Stop the session sweeper goroutine so it does not leak past exit.
		mgr.Shutdown()
		return httpServer.Shutdown(shutdownCtx)
	}
}
