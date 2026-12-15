package main

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"
	"github.com/petrusjohannesmaas/mercy-os/registry/internal/api"
	"github.com/petrusjohannesmaas/mercy-os/registry/internal/storage"
	"golang.org/x/crypto/bcrypt"
)

func TestMain(m *testing.M) {
	passwordCost = bcrypt.MinCost
	os.Exit(m.Run())
}

func noEnv(string) string { return "" }

type output struct{ out, err bytes.Buffer }

func (o *output) terminal(stdin string) terminal {
	return terminal{strings.NewReader(stdin), &o.out, &o.err}
}

func TestParseSize(t *testing.T) {
	good := map[string]int64{
		"0": 0, "123": 123, "4GiB": 4 << 30, "500MB": 500e6, "2gib": 2 << 30, "1.5GB": 1.5e9,
		"64 KiB": 64 << 10, "10b": 10, " 7MiB ": 7 << 20, "1TB": 1e12,
	}
	for in, want := range good {
		if got, err := parseSize(in); err != nil || got != want {
			t.Errorf("parseSize(%q) = %d, %v, want %d", in, got, err, want)
		}
	}
	for _, in := range []string{"", "GiB", "-1", "4XB", "1.2.3", "abc", "99999999999TiB", "4 G iB"} {
		if got, err := parseSize(in); err == nil {
			t.Errorf("parseSize(%q) = %d, want an error", in, got)
		}
	}
}

func TestServeFlagsAndEnvironment(t *testing.T) {
	var o output
	c, err := parseServeFlags(nil, noEnv, o.terminal(""))
	want := config{listen: ":5000", root: "/var/lib/mercy-registry", maxUpload: 4 << 30, minFree: 2 << 30}
	if err != nil || c != want {
		t.Fatalf("defaults = %+v, %v", c, err)
	}

	env := map[string]string{
		"MERCY_REGISTRY_LISTEN": ":6000", "MERCY_REGISTRY_ROOT": "/env/root",
		"MERCY_REGISTRY_CREDENTIALS": "/env/creds", "MERCY_REGISTRY_MAX_UPLOAD": "10MB", "MERCY_REGISTRY_MIN_FREE": "1GiB",
	}
	getenv := func(k string) string { return env[k] }
	c, err = parseServeFlags(nil, getenv, o.terminal(""))
	want = config{":6000", "/env/root", "/env/creds", 10e6, 1 << 30}
	if err != nil || c != want {
		t.Fatalf("environment = %+v, %v", c, err)
	}

	c, err = parseServeFlags([]string{"--listen", ":7000", "--max-upload", "5"}, getenv, o.terminal(""))
	if err != nil || c.listen != ":7000" || c.maxUpload != 5 || c.root != "/env/root" {
		t.Fatalf("a flag must beat the environment: %+v, %v", c, err)
	}
}

func TestServeFlagErrors(t *testing.T) {
	var o output
	if _, err := parseServeFlags([]string{"--max-upload", "lots"}, noEnv, o.terminal("")); err == nil {
		t.Error("a bad size flag was accepted")
	}
	if _, err := parseServeFlags(nil, func(k string) string {
		if k == "MERCY_REGISTRY_MIN_FREE" {
			return "x"
		}
		return ""
	}, o.terminal("")); err == nil || !strings.Contains(err.Error(), "MERCY_REGISTRY_MIN_FREE") {
		t.Errorf("a bad environment size must name the variable: %v", err)
	}
	if _, err := parseServeFlags([]string{"extra"}, noEnv, o.terminal("")); err == nil {
		t.Error("a stray argument was accepted")
	}
}

func TestHashPassword(t *testing.T) {
	var o output
	if code := run(context.Background(), []string{"hash-password", "dev"}, noEnv, o.terminal("s3cret\n")); code != 0 {
		t.Fatalf("exit %d: %s", code, o.err.String())
	}
	user, hash, _ := strings.Cut(strings.TrimSpace(o.out.String()), ":")
	if user != "dev" || bcrypt.CompareHashAndPassword([]byte(hash), []byte("s3cret")) != nil {
		t.Fatalf("bad line %q", o.out.String())
	}
	// The line works as a credentials file.
	if c, err := api.ParseCredentials(strings.NewReader(o.out.String())); err != nil || !c.Check("dev", "s3cret") {
		t.Errorf("the credentials package rejects the line: %v", err)
	}
}

func TestHashPasswordRefusals(t *testing.T) {
	tests := []struct {
		name  string
		args  []string
		stdin string
		code  int
	}{
		{"empty", []string{"hash-password", "dev"}, "", 1},
		{"only a newline", []string{"hash-password", "dev"}, "\n", 1},
		{"73 bytes", []string{"hash-password", "dev"}, strings.Repeat("a", 73), 1},
		{"colon in user", []string{"hash-password", "a:b"}, "pw", 1},
		{"empty user", []string{"hash-password", ""}, "pw", 1},
		{"no user", []string{"hash-password"}, "pw", 2},
		{"two users", []string{"hash-password", "a", "b"}, "pw", 2},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var o output
			if code := run(context.Background(), tt.args, noEnv, o.terminal(tt.stdin)); code != tt.code {
				t.Errorf("exit %d, want %d", code, tt.code)
			}
			if o.out.Len() != 0 {
				t.Errorf("printed %q", o.out.String())
			}
		})
	}
	var o output
	if run(context.Background(), []string{"hash-password", "dev"}, noEnv, o.terminal(strings.Repeat("a", 72))) != 0 {
		t.Error("72 bytes must be accepted")
	}
}

func TestVersionAndUnknownCommand(t *testing.T) {
	var o output
	if run(context.Background(), []string{"version"}, noEnv, o.terminal("")) != 0 || !strings.Contains(o.out.String(), version) {
		t.Errorf("version printed %q", o.out.String())
	}
	o = output{}
	if code := run(context.Background(), []string{"frobnicate"}, noEnv, o.terminal("")); code != 2 || !strings.Contains(o.err.String(), "unknown command") {
		t.Errorf("exit %d, %q", code, o.err.String())
	}
}

func TestHandlerRouting(t *testing.T) {
	mark := func(name string) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, name) })
	}
	h := newHandler(mark("api"), mark("ui"))
	tests := []struct {
		method, path, body, location string
		status                       int
	}{
		{"GET", "/", "", "/ui/", 302},
		{"GET", "/ui", "", "/ui/", 302},
		{"GET", "/ui/", "ui", "", 200},
		{"GET", "/ui/r/mercy/base", "ui", "", 200},
		{"GET", "/v2/", "api", "", 200},
		{"GET", "/v2/a/../b/manifests/x", "api", "", 200}, // reaches the API untouched, no redirect
		{"GET", "/other", "api", "", 200},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(tt.method, tt.path, nil))
		body := rec.Body.String()
		if tt.status == 302 {
			body = "" // the redirect page is not the point
		}
		if rec.Code != tt.status || body != tt.body || rec.Header().Get("Location") != tt.location {
			t.Errorf("%s: %d %q %q", tt.path, rec.Code, rec.Body.String(), rec.Header().Get("Location"))
		}
	}
}

func startServer(t *testing.T, cfg config) (base string, stop func() error) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	addr := make(chan net.Addr, 1)
	done := make(chan error, 1)
	cfg.listen = "127.0.0.1:0"
	go func() {
		done <- serve(ctx, cfg, slog.New(slog.NewJSONHandler(io.Discard, nil)), func(a net.Addr) { addr <- a })
	}()
	select {
	case a := <-addr:
		return "http://" + a.String(), func() error { cancel(); return <-done }
	case err := <-done:
		t.Fatalf("serve stopped: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not start")
	}
	return "", nil
}

func TestServeStopsOnContextAndReleasesTheDirectory(t *testing.T) {
	root := t.TempDir()
	creds := filepath.Join(t.TempDir(), "credentials")
	var o output
	run(context.Background(), []string{"hash-password", "dev"}, noEnv, o.terminal("pw"))
	os.WriteFile(creds, o.out.Bytes(), 0o600)

	base, stop := startServer(t, config{root: root, credentials: creds, maxUpload: 1 << 20})

	resp, err := http.Get(base + "/v2/")
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("WWW-Authenticate") == "" {
		t.Fatalf("ping: %v %v", resp, err)
	}
	resp.Body.Close()

	data := []byte("pushed over a real socket")
	d := digest.FromBytes(data)
	req, _ := http.NewRequest("POST", base+"/v2/a/blobs/uploads/?digest="+d.String(), bytes.NewReader(data))
	req.SetBasicAuth("dev", "pw")
	if resp, err = http.DefaultClient.Do(req); err != nil || resp.StatusCode != 201 {
		t.Fatalf("push: %v %v", resp, err)
	}
	resp.Body.Close()

	if err := stop(); err != nil {
		t.Fatalf("serve returned %v", err)
	}
	// The lock is free again, so the offline commands can open the directory.
	store, err := storage.Open(root, storage.Options{})
	if err != nil {
		t.Fatalf("the directory is still locked: %v", err)
	}
	store.Close()
}

func TestServeWithoutCredentialsIsReadOnly(t *testing.T) {
	base, stop := startServer(t, config{root: t.TempDir()})
	defer stop()
	resp, err := http.Post(base+"/v2/a/blobs/uploads/", "", nil)
	if err != nil || resp.StatusCode != 403 {
		t.Fatalf("POST: %v %v", resp, err)
	}
	resp.Body.Close()
}

func TestServeRefusesABadCredentialsFile(t *testing.T) {
	bad := filepath.Join(t.TempDir(), "credentials")
	os.WriteFile(bad, []byte("dev:notahash\n"), 0o600)
	err := serve(context.Background(), config{listen: "127.0.0.1:0", root: t.TempDir(), credentials: bad}, slog.New(slog.NewJSONHandler(io.Discard, nil)), nil)
	if err == nil {
		t.Fatal("no error")
	}
	if err := serve(context.Background(), config{listen: "127.0.0.1:0", root: t.TempDir(), credentials: bad + ".missing"}, slog.New(slog.NewJSONHandler(io.Discard, nil)), nil); err == nil {
		t.Fatal("a missing file was accepted")
	}
}

func TestServeRefusesADirectoryInUse(t *testing.T) {
	root := t.TempDir()
	_, stop := startServer(t, config{root: root})
	defer stop()
	err := serve(context.Background(), config{listen: "127.0.0.1:0", root: root}, slog.New(slog.NewJSONHandler(io.Discard, nil)), nil)
	if err == nil || !strings.Contains(err.Error(), "in use") {
		t.Fatalf("got %v", err)
	}
}

type fakeCleaner struct{ uploads, collections int }

func (f *fakeCleaner) CleanUploads(d time.Duration) (int, error) {
	if d != 24*time.Hour {
		panic("uploads must be idle for 24 hours")
	}
	f.uploads++
	return 3, nil
}

func (f *fakeCleaner) CollectGarbage(o storage.GCOptions) (storage.GCResult, error) {
	if o.Grace != 24*time.Hour || o.Untagged {
		panic("the hourly job uses a 24 hour grace and keeps untagged manifests")
	}
	f.collections++
	return storage.GCResult{Blobs: 2, Bytes: 10}, nil
}

func TestCleanupRunsAtStartAndEveryInterval(t *testing.T) {
	var logs bytes.Buffer
	f := &fakeCleaner{}
	ticks := make(chan time.Time)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		cleanupLoop(ctx, f, slog.New(slog.NewJSONHandler(&logs, nil)), ticks)
		close(done)
	}()
	ticks <- time.Time{}
	ticks <- time.Time{} // taken only once the first tick's work is done
	cancel()
	<-done
	if f.uploads != 3 || f.uploads != f.collections {
		t.Errorf("uploads %d, collections %d", f.uploads, f.collections)
	}
	if !strings.Contains(logs.String(), `"uploads_removed":3`) || !strings.Contains(logs.String(), `"bytes_freed":10`) {
		t.Errorf("the result is not logged: %s", logs.String())
	}
}

func TestGCRefusesAFolderThatIsNotARegistry(t *testing.T) {
	root := filepath.Join(t.TempDir(), "typo")
	var o output
	if code := run(context.Background(), []string{"gc", "--root", root}, noEnv, o.terminal("")); code != 1 {
		t.Fatalf("exit %d", code)
	}
	if _, err := os.Stat(root); err == nil {
		t.Error("gc created the folder")
	}
}

func TestGCCommand(t *testing.T) {
	root := t.TempDir()
	store, err := storage.Open(root, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	// A blob nobody links to, left over from an old upload.
	id, _ := store.StartUpload("r", "")
	store.AppendUpload("r", id, -1, strings.NewReader("orphan"))
	d := digest.FromBytes([]byte("orphan"))
	if err := store.FinishUpload("r", id, d); err != nil {
		t.Fatal(err)
	}
	store.DeleteBlob("r", d)
	store.Close()

	var o output
	if code := run(context.Background(), []string{"gc", "--root", root, "--grace", "0s"}, noEnv, o.terminal("")); code != 0 {
		t.Fatalf("exit %d: %s", code, o.err.String())
	}
	if !strings.Contains(o.out.String(), "removed 1 blobs, freeing 6 bytes") {
		t.Errorf("output %q", o.out.String())
	}

	// With the grace period the new file is kept.
	o = output{}
	run(context.Background(), []string{"gc", "--root", root, "--untagged"}, noEnv, o.terminal(""))
	if !strings.Contains(o.out.String(), "untagged manifests") {
		t.Errorf("--untagged is not reported: %q", o.out.String())
	}
}

func TestGCCommandErrors(t *testing.T) {
	var o output
	if code := run(context.Background(), []string{"gc", "extra"}, noEnv, o.terminal("")); code != 2 {
		t.Errorf("an extra argument: exit %d", code)
	}
	root := t.TempDir()
	store, _ := storage.Open(root, storage.Options{})
	defer store.Close()
	o = output{}
	code := run(context.Background(), []string{"gc", "--root", root}, noEnv, o.terminal(""))
	if code != 1 || !strings.Contains(o.err.String(), "still running") {
		t.Errorf("a locked directory: exit %d %q", code, o.err.String())
	}
}
