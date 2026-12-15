package api

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestLogging(t *testing.T) {
	var buf bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&buf, nil))
	h := Logging(log, newServer(t, testCredentials(t)))

	data := []byte("log me")
	req := httptest.NewRequest("POST", "/v2/mercy/base/blobs/uploads/?digest="+sum(data).String(), bytes.NewReader(data))
	req.SetBasicAuth(testUser, testPassword)
	req.RemoteAddr = "192.0.2.7:4242"
	h.ServeHTTP(httptest.NewRecorder(), req)

	req = httptest.NewRequest("GET", "/v2/mercy/base/blobs/"+sum(data).String(), nil)
	h.ServeHTTP(httptest.NewRecorder(), req)

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("want one record per request, got %d: %s", len(lines), buf.String())
	}
	var rec map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &rec); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"client": "192.0.2.7", "user": testUser, "method": "POST", "repository": "mercy/base", "status": 201.0,
		"reference": sum(data).String(), "bytes_received": float64(len(data))}
	for k, v := range want {
		if rec[k] != v {
			t.Errorf("%s = %v, want %v", k, rec[k], v)
		}
	}
	for _, k := range []string{"time", "bytes", "duration_ms"} {
		if _, ok := rec[k]; !ok {
			t.Errorf("record has no %s", k)
		}
	}
	if strings.Contains(buf.String(), "Authorization") || strings.Contains(buf.String(), testPassword) {
		t.Error("the log holds the credentials")
	}
	var get map[string]any
	json.Unmarshal([]byte(lines[1]), &get)
	if get["bytes"] != float64(len(data)) || get["status"] != 200.0 {
		t.Errorf("GET record = %v", get)
	}
}

// A recorder must keep sendfile and http.ResponseController working on a real connection.
func TestRecorderOverRealServer(t *testing.T) {
	var mu sync.Mutex
	var gotRC error
	h := newServer(t, testCredentials(t))
	data := bytes.Repeat([]byte("x"), 1<<20)
	d := pushBlob(t, h, "a", data)
	buf := &lockedBuffer{}
	log := slog.New(slog.NewJSONHandler(buf, nil))
	wrapped := Logging(log, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/flush" {
			mu.Lock()
			gotRC = http.NewResponseController(w).Flush()
			mu.Unlock()
			return
		}
		h.ServeHTTP(w, r)
	}))
	srv := httptest.NewServer(wrapped)
	defer srv.Close()

	resp, err := http.Get(srv.URL + "/v2/a/blobs/" + d.String())
	if err != nil {
		t.Fatal(err)
	}
	var got bytes.Buffer
	got.ReadFrom(resp.Body)
	resp.Body.Close()
	if !bytes.Equal(got.Bytes(), data) {
		t.Fatal("the download differs")
	}
	resp, _ = http.Get(srv.URL + "/flush")
	resp.Body.Close()
	mu.Lock()
	defer mu.Unlock()
	if gotRC != nil {
		t.Errorf("ResponseController.Flush: %v", gotRC)
	}
	if !strings.Contains(buf.String(), `"bytes":1048576`) {
		t.Errorf("byte count missing from %s", buf.String())
	}
}
