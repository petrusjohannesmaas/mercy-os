package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/petrusjohannesmaas/mercy-os/registry/internal/storage"
)

func TestBase(t *testing.T) {
	h := newServer(t, testCredentials(t))
	req := httptest.NewRequest("GET", "/v2/", nil) // no credentials
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	wantStatus(t, rec, http.StatusOK)
	wantHeader(t, rec, "Docker-Distribution-API-Version", "registry/2.0")
	// skopeo and podman only send a password after this challenge.
	wantHeader(t, rec, "WWW-Authenticate", `Basic realm="mercy-registry"`)
}

func TestUnknownPathAndMethod(t *testing.T) {
	h := newServer(t, testCredentials(t))
	wantError(t, do(t, h, "GET", "/v2/a/nothing", nil), 404, "NOT_FOUND")
	wantError(t, do(t, h, "POST", "/v2/", nil), 405, "UNSUPPORTED")
	rec := do(t, h, "PATCH", "/v2/a/manifests/x", nil)
	wantError(t, rec, 405, "UNSUPPORTED")
	wantHeader(t, rec, "Allow", "GET, HEAD, PUT, DELETE")
}

func TestAuth(t *testing.T) {
	h := newServer(t, testCredentials(t))
	tests := []struct {
		name      string
		user, pw  string
		set       bool
		wantCode  int
		wantReply string
	}{
		{"no credentials", "", "", false, 401, "UNAUTHORIZED"},
		{"wrong password", testUser, "nope", true, 401, "UNAUTHORIZED"},
		{"unknown user", "ghost", testPassword, true, 401, "UNAUTHORIZED"},
		{"right password", testUser, testPassword, true, 202, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest("POST", "/v2/a/blobs/uploads/", nil)
			if tt.set {
				req.SetBasicAuth(tt.user, tt.pw)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if tt.wantReply != "" {
				wantError(t, rec, tt.wantCode, tt.wantReply)
				wantHeader(t, rec, "WWW-Authenticate", `Basic realm="mercy-registry"`)
			} else {
				wantStatus(t, rec, tt.wantCode)
			}
		})
	}
}

func TestAuthRefusesBeforeReadingBody(t *testing.T) {
	h := newServer(t, testCredentials(t))
	body := &trackedBody{}
	req := httptest.NewRequest("PUT", "/v2/a/manifests/x", body)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	wantStatus(t, rec, 401)
	if body.read {
		t.Fatal("the body was read before the password was checked")
	}
}

type trackedBody struct{ read bool }

func (b *trackedBody) Read([]byte) (int, error) { b.read = true; return 0, bytes.ErrTooLarge }

func TestReadOnlyWithoutCredentials(t *testing.T) {
	h := newServer(t, nil)
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		req := httptest.NewRequest(method, "/v2/a/blobs/uploads/", nil)
		req.SetBasicAuth(testUser, testPassword)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		wantError(t, rec, 403, "DENIED")
		if !strings.Contains(rec.Body.String(), "this registry is read-only") {
			t.Errorf("%s: message %q", method, rec.Body.String())
		}
	}
	wantStatus(t, do(t, h, "GET", "/v2/", nil), 200)
}

func TestNameInvalid(t *testing.T) {
	h := newServer(t, testCredentials(t))
	for _, path := range []string{
		"/v2/a/../b/manifests/latest",
		"/v2/..%2f..%2fetc/blobs/uploads/",
		"/v2/UPPER/tags/list",
		"/v2/a//b/tags/list",
		"/v2/%2e%2e/tags/list",
	} {
		method := "GET"
		if strings.HasSuffix(path, "uploads/") {
			method = "POST"
		}
		t.Run(path, func(t *testing.T) {
			wantError(t, do(t, h, method, path, nil), 400, "NAME_INVALID")
		})
	}
	long := strings.Repeat("a", 256)
	wantError(t, do(t, h, "GET", "/v2/"+long+"/tags/list", nil), 400, "NAME_INVALID")
}

func TestUnknownErrors(t *testing.T) {
	h := newServer(t, testCredentials(t))
	d := sum([]byte("x")).String()
	wantError(t, do(t, h, "GET", "/v2/nope/tags/list", nil), 404, "NAME_UNKNOWN")
	wantError(t, do(t, h, "GET", "/v2/nope/blobs/"+d, nil), 404, "BLOB_UNKNOWN")
	wantError(t, do(t, h, "HEAD", "/v2/nope/blobs/"+d, nil), 404, "BLOB_UNKNOWN")
	wantError(t, do(t, h, "GET", "/v2/nope/manifests/latest", nil), 404, "MANIFEST_UNKNOWN")
	wantError(t, do(t, h, "GET", "/v2/nope/blobs/uploads/abc", nil), 404, "BLOB_UPLOAD_UNKNOWN")
	wantError(t, do(t, h, "GET", "/v2/nope/blobs/sha256:bad", nil), 400, "DIGEST_INVALID")
	wantError(t, do(t, h, "GET", "/v2/nope/blobs/md5:abc", nil), 400, "DIGEST_INVALID")
	wantError(t, do(t, h, "GET", "/v2/nope/manifests/-bad", nil), 404, "MANIFEST_UNKNOWN")
	wantError(t, do(t, h, "DELETE", "/v2/nope/manifests/-bad", nil), 404, "MANIFEST_UNKNOWN")
	wantError(t, do(t, h, "DELETE", "/v2/nope/blobs/"+d, nil), 404, "BLOB_UNKNOWN")
}

func TestErrorMapping(t *testing.T) {
	s := New(Options{})
	tests := []struct {
		err    error
		status int
		code   string
	}{
		{errUnsupportedType, 415, "MANIFEST_INVALID"},
		{storage.ErrTooLarge, 413, "SIZE_INVALID"},
		{storage.ErrInUse, 409, "DENIED"},
		{errors.Join(storage.ErrDigestInvalid, errUnknownForTest("remove /var/lib/mercy-registry/x")), 400, "DIGEST_INVALID"},
		{errBadUpload, 400, "BLOB_UPLOAD_INVALID"},
		{errBadPagination, 400, "PAGINATION_NUMBER_INVALID"},
		{errUnknownForTest("open /var/lib/mercy-registry/secret: permission denied"), 500, "UNKNOWN"},
	}
	for _, tt := range tests {
		rec := httptest.NewRecorder()
		s.fail(rec, httptest.NewRequest("GET", "/v2/", nil), tt.err)
		wantError(t, rec, tt.status, tt.code)
		if strings.Contains(rec.Body.String(), "/var/lib") {
			t.Errorf("the reply leaked a path: %s", rec.Body.String())
		}
	}
}

type errUnknownForTest string

func (e errUnknownForTest) Error() string { return string(e) }

func TestDiskFullMessage(t *testing.T) {
	rec := httptest.NewRecorder()
	New(Options{}).fail(rec, httptest.NewRequest("POST", "/v2/", nil), errDiskFull())
	wantError(t, rec, 507, "DENIED")
	if !strings.Contains(rec.Body.String(), "free disk space") {
		t.Errorf("message not clear: %s", rec.Body.String())
	}
}

func TestTagsListPaging(t *testing.T) {
	h := newServer(t, testCredentials(t))
	for _, tag := range []string{"a", "b", "c", "d", "e"} {
		pushManifest(t, h, "r", tag, "")
	}
	list := func(query string) (tags []string, link string) {
		rec := do(t, h, "GET", "/v2/r/tags/list"+query, nil)
		wantStatus(t, rec, 200)
		var body struct {
			Name string
			Tags []string
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Name != "r" {
			t.Fatalf("bad body %q", rec.Body.String())
		}
		if body.Tags == nil {
			t.Fatalf("tags is null: %s", rec.Body.String())
		}
		return body.Tags, rec.Header().Get("Link")
	}
	if tags, link := list(""); len(tags) != 5 || link != "" {
		t.Errorf("all = %v link %q", tags, link)
	}
	tags, link := list("?n=2")
	if strings.Join(tags, "") != "ab" || link != `</v2/r/tags/list?last=b&n=2>; rel="next"` {
		t.Errorf("page 1 = %v link %q", tags, link)
	}
	if tags, link := list("?n=2&last=b"); strings.Join(tags, "") != "cd" || link == "" {
		t.Errorf("page 2 = %v link %q", tags, link)
	}
	if tags, link := list("?n=2&last=d"); strings.Join(tags, "") != "e" || link != "" {
		t.Errorf("page 3 = %v link %q", tags, link)
	}
	if tags, link := list("?n=0"); len(tags) != 0 || link != "" {
		t.Errorf("n=0 = %v link %q", tags, link)
	}
	if tags, _ := list("?last=z"); len(tags) != 0 {
		t.Errorf("past the end = %v", tags)
	}
	wantError(t, do(t, h, "GET", "/v2/r/tags/list?n=-1", nil), 400, "PAGINATION_NUMBER_INVALID")
	wantError(t, do(t, h, "GET", "/v2/r/tags/list?n=x", nil), 400, "PAGINATION_NUMBER_INVALID")
}

func TestReferrers(t *testing.T) {
	h := newServer(t, testCredentials(t))
	subject, _ := pushManifest(t, h, "r", "base", "")
	sig := `"artifactType":"application/vnd.example.sig","subject":{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":"` + subject.String() + `","size":1},`
	_, _ = pushManifest(t, h, "r", "sig", sig)
	sbom := `"artifactType":"application/vnd.example.sbom","subject":{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":"` + subject.String() + `","size":1},`
	pushManifest(t, h, "r", "sbom", sbom)

	count := func(path string) (int, *httptest.ResponseRecorder) {
		rec := do(t, h, "GET", path, nil)
		wantStatus(t, rec, 200)
		wantHeader(t, rec, "Content-Type", "application/vnd.oci.image.index.v1+json")
		var idx struct {
			Manifests []map[string]any `json:"manifests"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &idx); err != nil || idx.Manifests == nil {
			t.Fatalf("bad index %q", rec.Body.String())
		}
		return len(idx.Manifests), rec
	}
	if n, rec := count("/v2/r/referrers/" + subject.String()); n != 2 || rec.Header().Get("OCI-Filters-Applied") != "" {
		t.Errorf("unfiltered: %d", n)
	}
	n, rec := count("/v2/r/referrers/" + subject.String() + "?artifactType=application/vnd.example.sig")
	if n != 1 {
		t.Errorf("filtered: %d", n)
	}
	wantHeader(t, rec, "OCI-Filters-Applied", "artifactType")
	if n, _ := count("/v2/unknown/repo/referrers/" + subject.String()); n != 0 {
		t.Errorf("unknown repository: %d", n)
	}
	wantError(t, do(t, h, "GET", "/v2/r/referrers/sha256:zz", nil), 400, "DIGEST_INVALID")
}
