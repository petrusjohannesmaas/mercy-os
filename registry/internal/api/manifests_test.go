package api

import (
	"bytes"
	"net/http"
	"strconv"
	"testing"
)

func TestManifestPushAndPull(t *testing.T) {
	h := newServer(t, testCredentials(t))
	layer := pushBlob(t, h, "m/n", []byte("layer"))
	d, body := pushManifest(t, h, "m/n", "1.0", "", layer)

	for _, ref := range []string{"1.0", d.String()} {
		rec := do(t, h, "GET", "/v2/m/n/manifests/"+ref, nil)
		wantStatus(t, rec, 200)
		wantHeader(t, rec, "Content-Type", "application/vnd.oci.image.manifest.v1+json")
		wantHeader(t, rec, "Docker-Content-Digest", d.String())
		if !bytes.Equal(rec.Body.Bytes(), body) {
			t.Errorf("%s: body differs", ref)
		}
		rec = do(t, h, "HEAD", "/v2/m/n/manifests/"+ref, nil)
		wantStatus(t, rec, 200)
		wantHeader(t, rec, "Docker-Content-Digest", d.String())
		wantHeader(t, rec, "Content-Length", itoa(len(body)))
	}
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestPutManifestResponse(t *testing.T) {
	h := newServer(t, testCredentials(t))
	subject, _ := pushManifest(t, h, "r", "base", "")
	extra := `"subject":{"mediaType":"application/vnd.oci.image.manifest.v1+json","digest":"` + subject.String() + `","size":1},`
	config := pushBlob(t, h, "r", []byte("{}"))
	body := []byte(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json",` + extra +
		`"config":{"mediaType":"application/vnd.oci.empty.v1+json","digest":"` + config.String() + `","size":2},"layers":[]}`)
	rec := do(t, h, "PUT", "/v2/r/manifests/att", body, "Content-Type", "application/vnd.oci.image.manifest.v1+json")
	wantStatus(t, rec, 201)
	d := sha256Digest(body)
	wantHeader(t, rec, "Location", "/v2/r/manifests/"+d.String())
	wantHeader(t, rec, "Docker-Content-Digest", d.String())
	wantHeader(t, rec, "OCI-Subject", subject.String())
}

func TestPutManifestContentTypeParameters(t *testing.T) {
	h := newServer(t, testCredentials(t))
	config := pushBlob(t, h, "r", []byte("{}"))
	body := []byte(`{"schemaVersion":2,"config":{"mediaType":"application/vnd.oci.empty.v1+json","digest":"` + config.String() + `","size":2},"layers":[]}`)
	rec := do(t, h, "PUT", "/v2/r/manifests/p", body, "Content-Type", "application/vnd.oci.image.manifest.v1+json; charset=utf-8")
	wantStatus(t, rec, 201)
	// It is served with the media type it was stored with, without the parameter.
	wantHeader(t, do(t, h, "GET", "/v2/r/manifests/p", nil), "Content-Type", "application/vnd.oci.image.manifest.v1+json")
}

func TestPutManifestByDigestWithTagParameter(t *testing.T) {
	h := newServer(t, testCredentials(t))
	config := pushBlob(t, h, "r", []byte("{}"))
	body := []byte(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json","config":{"mediaType":"application/vnd.oci.empty.v1+json","digest":"` + config.String() + `","size":2},"layers":[]}`)
	d := sha256Digest(body)
	rec := do(t, h, "PUT", "/v2/r/manifests/"+d.String()+"?tag=one&tag=two", body, "Content-Type", "application/vnd.oci.image.manifest.v1+json")
	wantStatus(t, rec, 201)
	if got := rec.Header().Values("OCI-Tag"); len(got) != 2 || got[0] != "one" || got[1] != "two" {
		t.Errorf("OCI-Tag = %v", got)
	}
	wantStatus(t, do(t, h, "HEAD", "/v2/r/manifests/two", nil), 200)

	// A bad tag refuses the whole push.
	rec = do(t, h, "PUT", "/v2/r/manifests/"+d.String()+"?tag=-bad", body, "Content-Type", "application/vnd.oci.image.manifest.v1+json")
	wantError(t, rec, 400, "MANIFEST_INVALID")
}

func TestPutManifestErrors(t *testing.T) {
	h := newServer(t, testCredentials(t))
	config := pushBlob(t, h, "r", []byte("{}"))
	good := []byte(`{"schemaVersion":2,"mediaType":"application/vnd.oci.image.manifest.v1+json","config":{"mediaType":"application/vnd.oci.empty.v1+json","digest":"` + config.String() + `","size":2},"layers":[]}`)
	const ct = "application/vnd.oci.image.manifest.v1+json"
	wrongDigest := sum([]byte("other")).String()
	missing := sum([]byte("missing")).String()
	missingRef := []byte(`{"schemaVersion":2,"mediaType":"` + ct + `","config":{"mediaType":"application/vnd.oci.empty.v1+json","digest":"` + missing + `","size":2},"layers":[]}`)

	tests := []struct {
		name   string
		ref    string
		body   []byte
		ct     string
		status int
		code   string
	}{
		{"docker type", "t", good, "application/vnd.docker.distribution.manifest.v2+json", 415, "MANIFEST_INVALID"},
		{"no type", "t", good, "", 415, "MANIFEST_INVALID"},
		{"not json", "t", []byte("nope"), ct, 400, "MANIFEST_INVALID"},
		{"bad tag", "-t", good, ct, 400, "MANIFEST_INVALID"},
		{"digest mismatch", wrongDigest, good, ct, 400, "DIGEST_INVALID"},
		{"missing config", "t", missingRef, ct, 400, "MANIFEST_BLOB_UNKNOWN"},
		{"too big", "t", append(append([]byte(`{"schemaVersion":2,"x":"`), bytes.Repeat([]byte("a"), 4<<20)...), `"}`...), ct, 413, "SIZE_INVALID"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var headers []string
			if tt.ct != "" {
				headers = []string{"Content-Type", tt.ct}
			}
			wantError(t, do(t, h, "PUT", "/v2/r/manifests/"+tt.ref, tt.body, headers...), tt.status, tt.code)
		})
	}
}

func TestManifestSizeLimitIsExact(t *testing.T) {
	if _, err := readLimited(bytes.NewReader(make([]byte, maxManifestSize)), maxManifestSize); err != nil {
		t.Errorf("exactly the limit: %v", err)
	}
	if _, err := readLimited(bytes.NewReader(make([]byte, maxManifestSize+1)), maxManifestSize); err == nil {
		t.Error("one byte over was accepted")
	}
}

func TestDeleteManifestAndTag(t *testing.T) {
	h := newServer(t, testCredentials(t))
	d, _ := pushManifest(t, h, "r", "a", "")
	wantStatus(t, do(t, h, "PUT", "/v2/r/manifests/b", mustGet(t, h, "/v2/r/manifests/a"), "Content-Type", "application/vnd.oci.image.manifest.v1+json"), 201)

	wantStatus(t, do(t, h, "DELETE", "/v2/r/manifests/a", nil), 202)
	wantError(t, do(t, h, "GET", "/v2/r/manifests/a", nil), 404, "MANIFEST_UNKNOWN")
	wantStatus(t, do(t, h, "GET", "/v2/r/manifests/b", nil), 200) // another tag, same manifest

	wantStatus(t, do(t, h, "DELETE", "/v2/r/manifests/"+d.String(), nil), 202)
	wantError(t, do(t, h, "GET", "/v2/r/manifests/b", nil), 404, "MANIFEST_UNKNOWN")
	wantError(t, do(t, h, "DELETE", "/v2/r/manifests/"+d.String(), nil), 404, "MANIFEST_UNKNOWN")
}

func mustGet(t *testing.T, h http.Handler, path string) []byte {
	t.Helper()
	rec := do(t, h, "GET", path, nil)
	wantStatus(t, rec, 200)
	return rec.Body.Bytes()
}

func TestInUseIsRefused(t *testing.T) {
	h := newServer(t, testCredentials(t))
	layer := pushBlob(t, h, "r", []byte("layer"))
	pushManifest(t, h, "r", "1", "", layer)
	wantError(t, do(t, h, "DELETE", "/v2/r/blobs/"+layer.String(), nil), 409, "DENIED")
}
