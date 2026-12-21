package api

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/opencontainers/go-digest"
	"github.com/petrusjohannesmaas/mercy-os/registry/internal/storage"
	"golang.org/x/crypto/bcrypt"
)

const (
	testUser     = "dev"
	testPassword = "correct horse"
)

func testCredentials(t *testing.T) *Credentials {
	t.Helper()
	hash, err := bcrypt.GenerateFromPassword([]byte(testPassword), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	c, err := ParseCredentials(strings.NewReader(testUser + ":" + string(hash) + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// newServer returns a handler over a fresh store. Pass nil credentials for a read-only one.
func newServer(t *testing.T, creds *Credentials) *Server {
	t.Helper()
	store, err := storage.Open(t.TempDir(), storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return New(Options{Store: store, Credentials: creds})
}

// do sends a request as the test user.
func do(t *testing.T, h http.Handler, method, path string, body []byte, headers ...string) *httptest.ResponseRecorder {
	t.Helper()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req := httptest.NewRequest(method, path, rd)
	req.SetBasicAuth(testUser, testPassword)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func sum(b []byte) digest.Digest { return digest.FromBytes(b) }

func wantStatus(t *testing.T, rec *httptest.ResponseRecorder, status int) {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status = %d, want %d, body %q", rec.Code, status, rec.Body.String())
	}
}

func wantError(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	wantStatus(t, rec, status)
	var body errorBody
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || len(body.Errors) != 1 {
		t.Fatalf("body %q is not one spec error: %v", rec.Body.String(), err)
	}
	if body.Errors[0].Code != code {
		t.Fatalf("code = %q, want %q (%s)", body.Errors[0].Code, code, body.Errors[0].Message)
	}
}

func wantHeader(t *testing.T, rec *httptest.ResponseRecorder, key, want string) {
	t.Helper()
	if got := rec.Header().Get(key); got != want {
		t.Fatalf("header %s = %q, want %q", key, got, want)
	}
}

// pushBlob stores data in repo with a monolithic upload.
func pushBlob(t *testing.T, h http.Handler, repo string, data []byte) digest.Digest {
	t.Helper()
	d := sum(data)
	rec := do(t, h, "POST", "/v2/"+repo+"/blobs/uploads/?digest="+d.String(), data)
	wantStatus(t, rec, http.StatusCreated)
	return d
}

// pushManifest stores a manifest with the given config and layers and returns its digest.
func pushManifest(t *testing.T, h http.Handler, repo, ref string, extra string, blobs ...digest.Digest) (digest.Digest, []byte) {
	t.Helper()
	config := pushBlob(t, h, repo, []byte("{}"))
	layers := ""
	for i, b := range blobs {
		if i > 0 {
			layers += ","
		}
		size := do(t, h, "HEAD", "/v2/"+repo+"/blobs/"+b.String(), nil).Header().Get("Content-Length")
		layers += fmt.Sprintf(`{"mediaType":"application/octet-stream","digest":%q,"size":%s}`, b, size)
	}
	body := []byte(fmt.Sprintf(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json",%s"config":{"mediaType":"application/vnd.oci.empty.v1+json","digest":%q,"size":2},"layers":[%s]}`,
		extra, config, layers))
	rec := do(t, h, "PUT", "/v2/"+repo+"/manifests/"+ref, body, "Content-Type", "application/vnd.oci.image.manifest.v1+json")
	wantStatus(t, rec, http.StatusCreated)
	return sha256Digest(body), body
}

func sha256Digest(b []byte) digest.Digest {
	h := sha256.Sum256(b)
	return digest.NewDigestFromBytes(digest.SHA256, h[:])
}

func errDiskFull() error { return storage.ErrDiskFull }
