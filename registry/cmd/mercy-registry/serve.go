package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/petrusjohannesmaas/mercy-os/registry/internal/api"
	"github.com/petrusjohannesmaas/mercy-os/registry/internal/storage"
	"github.com/petrusjohannesmaas/mercy-os/registry/internal/ui"
)

const (
	shutdownTimeout = 30 * time.Second
	cleanupEvery    = time.Hour
	uploadIdleLimit = 24 * time.Hour
	gcGrace         = 24 * time.Hour
)

func serveCommand(ctx context.Context, args []string, getenv func(string) string, t terminal) error {
	cfg, err := parseServeFlags(args, getenv, t)
	if err != nil {
		return err
	}
	log := slog.New(slog.NewJSONHandler(t.out, nil))
	return serve(ctx, cfg, log, nil)
}

// serve runs the registry until ctx ends, then stops it within the shutdown timeout. ready, if
// not nil, is called with the address once the registry accepts connections.
func serve(ctx context.Context, cfg config, log *slog.Logger, ready func(net.Addr)) error {
	store, err := storage.Open(cfg.root, storage.Options{MaxUpload: cfg.maxUpload, MinFree: cfg.minFree})
	if err != nil {
		return err
	}
	defer store.Close()

	var creds *api.Credentials
	if cfg.credentials != "" {
		if creds, err = api.LoadCredentials(cfg.credentials); err != nil {
			return fmt.Errorf("credentials file: %w", err)
		}
	}
	if creds.Empty() {
		log.Warn("no credentials, the registry is read-only")
	}

	handler := newHandler(api.New(api.Options{Store: store, Credentials: creds, Logger: log}), ui.New(store))
	srv := &http.Server{
		Handler:           api.Logging(log, handler),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		// No read or write timeout, because one upload or download can take minutes.
	}
	ln, err := net.Listen("tcp", cfg.listen)
	if err != nil {
		return err
	}

	cleanupCtx, stopCleanup := context.WithCancel(ctx)
	cleanupDone := make(chan struct{})
	go func() {
		defer close(cleanupDone)
		cleanupLoop(cleanupCtx, store, log, cleanupEvery)
	}()
	defer func() {
		stopCleanup()
		<-cleanupDone // the store must stay open until the job has stopped
	}()

	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()
	log.Info("listening", "address", ln.Addr().String(), "root", cfg.root, "version", version)
	if ready != nil {
		ready(ln.Addr())
	}

	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		srv.Close()
		return fmt.Errorf("shutdown: %w", err)
	}
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// newHandler sends /v2/ to the API and /ui/ to the web pages. It does not use http.ServeMux,
// which would redirect a path that holds "..", and the API answers those with NAME_INVALID.
func newHandler(apiHandler, uiHandler http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		switch {
		case p == "/" && isRead(r.Method):
			http.Redirect(w, r, "/ui/", http.StatusFound)
		case p == "/ui" && isRead(r.Method):
			http.Redirect(w, r, "/ui/", http.StatusFound)
		case len(p) >= 4 && p[:4] == "/ui/":
			uiHandler.ServeHTTP(w, r)
		default:
			apiHandler.ServeHTTP(w, r) // also answers unknown paths with a JSON 404
		}
	})
}

func isRead(method string) bool { return method == http.MethodGet || method == http.MethodHead }

// cleaner is what the hourly job needs from the store.
type cleaner interface {
	CleanUploads(olderThan time.Duration) (int, error)
	CollectGarbage(storage.GCOptions) (storage.GCResult, error)
}

// cleanupLoop cleans once at start and then every interval, until ctx ends.
func cleanupLoop(ctx context.Context, store cleaner, log *slog.Logger, every time.Duration) {
	cleanupOnce(store, log)
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cleanupOnce(store, log)
		}
	}
}

// cleanupOnce removes uploads idle for 24 hours, then garbage older than the 24 hour grace.
func cleanupOnce(store cleaner, log *slog.Logger) {
	uploads, err := store.CleanUploads(uploadIdleLimit)
	if err != nil {
		log.Error("clean-up of uploads failed", "error", err.Error())
	}
	res, err := store.CollectGarbage(storage.GCOptions{Grace: gcGrace})
	if err != nil {
		log.Error("garbage collection failed", "error", err.Error())
		return
	}
	log.Info("clean-up finished", "uploads_removed", uploads, "blobs_removed", res.Blobs, "bytes_freed", res.Bytes)
}
