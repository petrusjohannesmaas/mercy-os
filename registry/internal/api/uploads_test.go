package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/opencontainers/go-digest"
)

func TestChunkedUpload(t *testing.T) {
	h := newServer(t, testCredentials(t))
	data := []byte("hello registry, in three parts")
	d := sum(data)

	rec := do(t, h, "POST", "/v2/a/b/blobs/uploads/", nil)
	wantStatus(t, rec, http.StatusAccepted)
	wantHeader(t, rec, "Range", "0-0")
	loc := rec.Header().Get("Location")
	if !strings.HasPrefix(loc, "/v2/a/b/blobs/uploads/") || rec.Header().Get("Docker-Upload-UUID") == "" {
		t.Fatalf("bad location %q", loc)
	}

	rec = do(t, h, "PATCH", loc, data[:10], "Content-Range", "0-9")
	wantStatus(t, rec, http.StatusAccepted)
	wantHeader(t, rec, "Range", "0-9")

	rec = do(t, h, "GET", loc, nil)
	wantStatus(t, rec, http.StatusNoContent)
	wantHeader(t, rec, "Range", "0-9")

	// No Content-Range appends at the end.
	rec = do(t, h, "PATCH", loc, data[10:20])
	wantStatus(t, rec, http.StatusAccepted)
	wantHeader(t, rec, "Range", "0-19")

	// The last chunk travels on the PUT.
	rec = do(t, h, "PUT", loc+"?digest="+d.String(), data[20:], "Content-Range", "20-29")
	wantStatus(t, rec, http.StatusCreated)
	wantHeader(t, rec, "Docker-Content-Digest", d.String())
	wantHeader(t, rec, "Location", "/v2/a/b/blobs/"+d.String())

	rec = do(t, h, "GET", "/v2/a/b/blobs/"+d.String(), nil)
	wantStatus(t, rec, 200)
	if rec.Body.String() != string(data) {
		t.Fatalf("pulled %q", rec.Body.String())
	}
	wantError(t, do(t, h, "GET", loc, nil), 404, "BLOB_UPLOAD_UNKNOWN")
}

func TestRangedChunkNeedsALength(t *testing.T) {
	h := newServer(t, testCredentials(t))
	loc := do(t, h, "POST", "/v2/a/blobs/uploads/", nil).Header().Get("Location")
	req := httptest.NewRequest("PATCH", loc, strings.NewReader("123456"))
	req.ContentLength = -1 // what a chunked request looks like
	req.Header.Set("Content-Range", "0-4")
	req.SetBasicAuth(testUser, testPassword)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	wantError(t, rec, 411, "BLOB_UPLOAD_INVALID")
	// Nothing was kept, so the right request still works.
	wantStatus(t, do(t, h, "PATCH", loc, []byte("12345"), "Content-Range", "0-4"), 202)
}

func TestPutWithoutBody(t *testing.T) {
	h := newServer(t, testCredentials(t))
	data := []byte("all in the patch")
	loc := do(t, h, "POST", "/v2/a/blobs/uploads/", nil).Header().Get("Location")
	wantStatus(t, do(t, h, "PATCH", loc, data), http.StatusAccepted)
	wantStatus(t, do(t, h, "PUT", loc+"?digest="+sum(data).String(), nil), http.StatusCreated)
}

func TestOutOfOrderChunk(t *testing.T) {
	h := newServer(t, testCredentials(t))
	loc := do(t, h, "POST", "/v2/a/blobs/uploads/", nil).Header().Get("Location")
	wantStatus(t, do(t, h, "PATCH", loc, []byte("12345"), "Content-Range", "0-4"), 202)
	rec := do(t, h, "PATCH", loc, []byte("xyz"), "Content-Range", "10-12")
	wantError(t, rec, 416, "BLOB_UPLOAD_INVALID")
	wantHeader(t, rec, "Range", "0-4")
	wantHeader(t, rec, "Location", loc)
}

func TestBadContentRange(t *testing.T) {
	h := newServer(t, testCredentials(t))
	loc := do(t, h, "POST", "/v2/a/blobs/uploads/", nil).Header().Get("Location")
	for _, tt := range []struct{ name, header, body string }{
		{"not a range", "bytes 0-4", "12345"},
		{"letters", "a-b", "12345"},
		{"backwards", "4-0", "12345"},
		{"body too short", "0-9", "12345"},
		{"body too long", "0-2", "12345"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			wantError(t, do(t, h, "PATCH", loc, []byte(tt.body), "Content-Range", tt.header), 400, "BLOB_UPLOAD_INVALID")
		})
	}
	// Nothing was written by the refused chunks.
	wantHeader(t, do(t, h, "GET", loc, nil), "Range", "0-0")
}

func TestDigestMismatch(t *testing.T) {
	h := newServer(t, testCredentials(t))
	wrong := sum([]byte("something else")).String()

	wantError(t, do(t, h, "POST", "/v2/a/blobs/uploads/?digest="+wrong, []byte("data")), 400, "DIGEST_INVALID")

	loc := do(t, h, "POST", "/v2/a/blobs/uploads/", nil).Header().Get("Location")
	wantError(t, do(t, h, "PUT", loc+"?digest="+wrong, []byte("data")), 400, "DIGEST_INVALID")
	// Nothing was stored.
	wantError(t, do(t, h, "GET", "/v2/a/blobs/"+wrong, nil), 404, "BLOB_UNKNOWN")
	wantError(t, do(t, h, "GET", loc, nil), 404, "BLOB_UPLOAD_UNKNOWN")
}

func TestPutNeedsValidDigest(t *testing.T) {
	h := newServer(t, testCredentials(t))
	loc := do(t, h, "POST", "/v2/a/blobs/uploads/", nil).Header().Get("Location")
	wantError(t, do(t, h, "PUT", loc, nil), 400, "DIGEST_INVALID")
	wantError(t, do(t, h, "PUT", loc+"?digest=sha256:short", nil), 400, "DIGEST_INVALID")
	wantError(t, do(t, h, "PUT", loc+"?digest=md5:"+strings.Repeat("a", 32), nil), 400, "DIGEST_INVALID")
	// The session survives a malformed digest.
	wantStatus(t, do(t, h, "GET", loc, nil), 204)
}

func TestMonolithicSha512AndEmptyBlob(t *testing.T) {
	h := newServer(t, testCredentials(t))
	data := []byte("sha512 data")
	d := digest.SHA512.FromBytes(data)
	rec := do(t, h, "POST", "/v2/a/blobs/uploads/?digest="+d.String(), data)
	wantStatus(t, rec, 201)
	wantHeader(t, rec, "Docker-Content-Digest", d.String())

	empty := digest.SHA256.FromBytes(nil)
	wantStatus(t, do(t, h, "POST", "/v2/a/blobs/uploads/?digest="+empty.String(), []byte{}), 201)
	rec = do(t, h, "HEAD", "/v2/a/blobs/"+empty.String(), nil)
	wantStatus(t, rec, 200)
	wantHeader(t, rec, "Content-Length", "0")
}

func TestStartUploadAlgorithm(t *testing.T) {
	h := newServer(t, testCredentials(t))
	data := []byte("sha512 chunk")
	d := digest.SHA512.FromBytes(data)
	loc := do(t, h, "POST", "/v2/a/blobs/uploads/?digest-algorithm=sha512", nil).Header().Get("Location")
	wantStatus(t, do(t, h, "PUT", loc+"?digest="+d.String(), data), 201)
	wantError(t, do(t, h, "POST", "/v2/a/blobs/uploads/?digest-algorithm=md5", nil), 400, "DIGEST_INVALID")
}

func TestCancelUpload(t *testing.T) {
	h := newServer(t, testCredentials(t))
	loc := do(t, h, "POST", "/v2/a/blobs/uploads/", nil).Header().Get("Location")
	wantStatus(t, do(t, h, "DELETE", loc, nil), 204)
	wantError(t, do(t, h, "GET", loc, nil), 404, "BLOB_UPLOAD_UNKNOWN")
	wantError(t, do(t, h, "DELETE", loc, nil), 404, "BLOB_UPLOAD_UNKNOWN")
}

func TestUploadBelongsToItsRepository(t *testing.T) {
	h := newServer(t, testCredentials(t))
	loc := do(t, h, "POST", "/v2/a/blobs/uploads/", nil).Header().Get("Location")
	other := strings.Replace(loc, "/v2/a/", "/v2/b/", 1)
	wantError(t, do(t, h, "GET", other, nil), 404, "BLOB_UPLOAD_UNKNOWN")
}

func TestMount(t *testing.T) {
	h := newServer(t, testCredentials(t))
	d := pushBlob(t, h, "src", []byte("shared bytes"))

	rec := do(t, h, "POST", "/v2/dst/blobs/uploads/?mount="+d.String()+"&from=src", nil)
	wantStatus(t, rec, 201)
	wantHeader(t, rec, "Location", "/v2/dst/blobs/"+d.String())
	wantStatus(t, do(t, h, "HEAD", "/v2/dst/blobs/"+d.String(), nil), 200)

	// Without "from" the registry does not look at other repositories.
	rec = do(t, h, "POST", "/v2/other/blobs/uploads/?mount="+d.String(), nil)
	wantStatus(t, rec, 202)
	wantError(t, do(t, h, "HEAD", "/v2/other/blobs/"+d.String(), nil), 404, "BLOB_UNKNOWN")

	// A source that does not hold the blob, or does not exist, starts a normal upload.
	missing := sum([]byte("nobody has this")).String()
	wantStatus(t, do(t, h, "POST", "/v2/dst/blobs/uploads/?mount="+missing+"&from=src", nil), 202)
	wantStatus(t, do(t, h, "POST", "/v2/dst/blobs/uploads/?mount="+d.String()+"&from=nowhere", nil), 202)
	wantStatus(t, do(t, h, "POST", "/v2/dst/blobs/uploads/?mount="+d.String()+"&from=../x", nil), 202)
	wantError(t, do(t, h, "POST", "/v2/BAD/blobs/uploads/?mount="+d.String()+"&from=src", nil), 400, "NAME_INVALID")
}

func TestBlobRangeAndHeaders(t *testing.T) {
	h := newServer(t, testCredentials(t))
	data := []byte("0123456789")
	d := pushBlob(t, h, "a", data)
	path := "/v2/a/blobs/" + d.String()

	rec := do(t, h, "GET", path, nil)
	wantStatus(t, rec, 200)
	wantHeader(t, rec, "Docker-Content-Digest", d.String())
	wantHeader(t, rec, "Content-Type", "application/octet-stream")
	wantHeader(t, rec, "X-Content-Type-Options", "nosniff")
	wantHeader(t, rec, "Content-Length", "10")

	rec = do(t, h, "HEAD", path, nil)
	wantStatus(t, rec, 200)
	wantHeader(t, rec, "Content-Length", "10")
	wantHeader(t, rec, "Docker-Content-Digest", d.String())
	if rec.Body.Len() != 0 {
		t.Error("HEAD sent a body")
	}

	rec = do(t, h, "GET", path, nil, "Range", "bytes=3-5")
	wantStatus(t, rec, 206)
	wantHeader(t, rec, "Content-Range", "bytes 3-5/10")
	if rec.Body.String() != "345" {
		t.Errorf("range body %q", rec.Body.String())
	}
	wantStatus(t, do(t, h, "GET", path, nil, "Range", "bytes=50-60"), 416)
}

func TestDeleteBlob(t *testing.T) {
	h := newServer(t, testCredentials(t))
	d := pushBlob(t, h, "a", []byte("bye"))
	wantStatus(t, do(t, h, "DELETE", "/v2/a/blobs/"+d.String(), nil), 202)
	wantError(t, do(t, h, "GET", "/v2/a/blobs/"+d.String(), nil), 404, "BLOB_UNKNOWN")
}

func TestUploadMethods(t *testing.T) {
	h := newServer(t, testCredentials(t))
	rec := do(t, h, "GET", "/v2/a/blobs/uploads/", nil)
	wantError(t, rec, 405, "UNSUPPORTED")
	wantHeader(t, rec, "Allow", "POST")
	wantError(t, do(t, h, "POST", "/v2/a/blobs/uploads/abc", nil), 405, "UNSUPPORTED")
}
