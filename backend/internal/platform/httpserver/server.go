// Package httpserver runs the HTTP server shared by all roles: the health endpoints for every role (ADR-0006) and
// whatever the caller mounts on the mux (the API and UI for the api role). Every request passes Go's cross-origin
// protection against CSRF (ADR-0010) and the request id, access log and panic recovery middleware (ADR-0016).
package httpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/intelcron/intelcron/internal/platform/logging"
)

// Check reports whether a dependency (database, …) is ready. A nil error means ready.
type Check func(ctx context.Context) error

// NewHandler returns the root handler: /healthz, /readyz (running the named checks) and anything mux
// registers, wrapped in cross-origin protection and in the request id, access log and panic recovery
// middleware (ADR-0016), which log to log.
func NewHandler(mux *http.ServeMux, checks map[string]Check, log *slog.Logger) http.Handler {
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok"})
	})
	mux.Handle("GET /readyz", readyHandler(checks, log))
	return withLogging(http.NewCrossOriginProtection().Handler(mux), log)
}

// readyTimeout bounds a readiness probe; the checks run at the same time, so one that hangs cannot use up another's
// time.
const readyTimeout = 2 * time.Second

// readyHandler answers /readyz: 200 when every check passes, else 503 naming the checks that failed. It logs why a
// check failed at debug, like the probe's own access line, as orchestrators probe every few seconds.
func readyHandler(checks map[string]Check, log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
		defer cancel()
		var (
			mu      sync.Mutex
			wg      sync.WaitGroup
			ready   = true
			results = make(map[string]string, len(checks))
		)
		for name, check := range checks {
			wg.Go(func() {
				err := check(ctx)
				mu.Lock()
				defer mu.Unlock()
				if err != nil {
					ready, results[name] = false, "unavailable"
					log.LogAttrs(ctx, slog.LevelDebug, "readiness check failed",
						slog.String("check", name), slog.Any(logging.KeyError, err))
					return
				}
				results[name] = "ok"
			})
		}
		wg.Wait()
		if !ready {
			writeJSON(w, http.StatusServiceUnavailable, map[string]any{"status": "unavailable", "checks": results})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"status": "ok", "checks": results})
	})
}

// Run serves h on addr until ctx is cancelled, then shuts down gracefully within shutdownTimeout.
// ready, if not nil, receives the bound address once the server listens.
func Run(
	ctx context.Context,
	addr string,
	h http.Handler,
	shutdownTimeout time.Duration,
	log *slog.Logger,
	ready chan<- string,
) error {
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w", addr, err)
	}
	srv := &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 10 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return context.WithoutCancel(ctx) },
	}
	log.LogAttrs(ctx, slog.LevelInfo, "http server listening", slog.String("addr", ln.Addr().String()))
	if ready != nil {
		ready <- ln.Addr().String()
	}

	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()

	select {
	case err := <-errc:
		return fmt.Errorf("serve http on %s: %w", addr, err)
	case <-ctx.Done():
	}

	log.InfoContext(ctx, "http server shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shut down http server: %w", err)
	}
	if err := <-errc; !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("serve http on %s: %w", addr, err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	// The header is sent: a failed write means the client went away, and there is nothing left to do.
	_ = json.NewEncoder(w).Encode(v)
}
