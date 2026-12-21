package ui

import (
	"bytes"
	"encoding/json"
	"html/template"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"
	specs "github.com/opencontainers/image-spec/specs-go"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/petrusjohannesmaas/mercy-os/registry/internal/storage"
)

func TestMain(m *testing.M) {
	time.Local = time.UTC // so the times on the pages do not depend on the machine
	os.Exit(m.Run())
}

type env struct {
	t     *testing.T
	root  string
	store *storage.FS
	h     http.Handler
}

func newEnv(t *testing.T) *env {
	t.Helper()
	root := t.TempDir()
	store, err := storage.Open(root, storage.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return &env{t: t, root: root, store: store, h: New(store, slog.New(slog.DiscardHandler))}
}

func (e *env) blob(repo string, data []byte) v1.Descriptor {
	e.t.Helper()
	id, err := e.store.StartUpload(repo, "")
	if err != nil {
		e.t.Fatal(err)
	}
	if _, err := e.store.AppendUpload(repo, id, -1, bytes.NewReader(data)); err != nil {
		e.t.Fatal(err)
	}
	d := digest.FromBytes(data)
	if err := e.store.FinishUpload(repo, id, d); err != nil {
		e.t.Fatal(err)
	}
	return v1.Descriptor{Digest: d, Size: int64(len(data))}
}

// file is one layer of a test artifact.
type file struct {
	title string
	data  []byte
}

type artifact struct {
	tags         []string
	artifactType string
	emptyConfig  bool // use the OCI empty config instead of a real one
	annotations  map[string]string
	subject      *v1.Descriptor
	files        []file
}

func (e *env) push(repo string, a artifact) storage.Manifest {
	e.t.Helper()
	var config v1.Descriptor
	if a.emptyConfig {
		config = e.blob(repo, []byte("{}"))
		config.MediaType = v1.MediaTypeEmptyJSON
	} else {
		config = e.blob(repo, []byte(`{"os":"linux"}`))
		config.MediaType = "application/vnd.mercy.config.v1+json"
	}
	m := v1.Manifest{
		Versioned:    specs.Versioned{SchemaVersion: 2},
		MediaType:    v1.MediaTypeImageManifest,
		ArtifactType: a.artifactType,
		Config:       config,
		Annotations:  a.annotations,
		Subject:      a.subject,
	}
	for _, f := range a.files {
		d := e.blob(repo, f.data)
		d.MediaType = "application/octet-stream"
		if f.title != "" {
			d.Annotations = map[string]string{v1.AnnotationTitle: f.title}
		}
		m.Layers = append(m.Layers, d)
	}
	if m.Layers == nil {
		m.Layers = []v1.Descriptor{}
	}
	body, err := json.Marshal(m)
	if err != nil {
		e.t.Fatal(err)
	}
	got, err := e.store.PutManifest(repo, storage.ManifestPut{MediaType: m.MediaType, Body: body, Tags: a.tags})
	if err != nil {
		e.t.Fatal(err)
	}
	return got
}

func (e *env) pushIndex(repo string, tags []string, children ...storage.Manifest) storage.Manifest {
	e.t.Helper()
	idx := v1.Index{Versioned: specs.Versioned{SchemaVersion: 2}, MediaType: v1.MediaTypeImageIndex, Manifests: []v1.Descriptor{}}
	for _, c := range children {
		idx.Manifests = append(idx.Manifests, v1.Descriptor{MediaType: c.MediaType, Digest: c.Digest, Size: int64(len(c.Body))})
	}
	body, _ := json.Marshal(idx)
	got, err := e.store.PutManifest(repo, storage.ManifestPut{MediaType: idx.MediaType, Body: body, Tags: tags})
	if err != nil {
		e.t.Fatal(err)
	}
	return got
}

// setPushTime changes the time a tag file was last written, which the pages show as push time.
func (e *env) setPushTime(repo, tag string, at time.Time) {
	e.t.Helper()
	if err := os.Chtimes(filepath.Join(e.root, "repositories", repo, "_tags", tag), at, at); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) do(method, target string, header ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, nil)
	req.Host = "registry.lan:5000"
	for i := 0; i+1 < len(header); i += 2 {
		req.Header.Set(header[i], header[i+1])
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func (e *env) get(target string) *httptest.ResponseRecorder { return e.do(http.MethodGet, target) }

// brokenTemplate writes some output and then fails.
func brokenTemplate(t *testing.T) *template.Template {
	t.Helper()
	return template.Must(template.New("x").Parse(`{{define "base"}}before {{.Missing}} after{{end}}`))
}
