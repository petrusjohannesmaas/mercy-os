package storage

import (
	"bytes"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"
	specs "github.com/opencontainers/image-spec/specs-go"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"
)

// clock is a store clock the tests can move.
type clock struct {
	mu sync.Mutex
	t  time.Time
}

func newClock() *clock { return &clock{t: time.Now()} }

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func openAt(t *testing.T, root string, o Options) *FS {
	t.Helper()
	s, err := Open(root, o)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func newFS(t *testing.T, o Options) *FS {
	t.Helper()
	return openAt(t, t.TempDir(), o)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func putBlob(t *testing.T, s Store, repo string, data []byte) digest.Digest {
	t.Helper()
	id, err := s.StartUpload(repo, "")
	must(t, err)
	_, err = s.AppendUpload(repo, id, -1, bytes.NewReader(data))
	must(t, err)
	d := digest.FromBytes(data)
	must(t, s.FinishUpload(repo, id, d))
	return d
}

func blobDesc(mediaType string, data []byte) v1.Descriptor {
	return v1.Descriptor{MediaType: mediaType, Digest: digest.FromBytes(data), Size: int64(len(data))}
}

func marshal(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	must(t, err)
	return b
}

// pushImage pushes a config and layers, then an image manifest for them.
func pushImage(t *testing.T, s Store, repo string, tags []string, subject *v1.Descriptor, artifactType string, layers ...string) Manifest {
	t.Helper()
	config := []byte(`{"layers":"` + strings.Join(layers, ",") + `"}`)
	putBlob(t, s, repo, config)
	m := v1.Manifest{
		Versioned:    specs.Versioned{SchemaVersion: 2},
		MediaType:    v1.MediaTypeImageManifest,
		ArtifactType: artifactType,
		Config:       blobDesc(v1.MediaTypeImageConfig, config),
		Subject:      subject,
	}
	for _, l := range layers {
		putBlob(t, s, repo, []byte(l))
		m.Layers = append(m.Layers, blobDesc(v1.MediaTypeImageLayer, []byte(l)))
	}
	got, err := s.PutManifest(repo, ManifestPut{MediaType: m.MediaType, Body: marshal(t, m), Tags: tags})
	must(t, err)
	return got
}

func pushIndex(t *testing.T, s Store, repo string, tags []string, children ...Manifest) Manifest {
	t.Helper()
	idx := v1.Index{Versioned: specs.Versioned{SchemaVersion: 2}, MediaType: v1.MediaTypeImageIndex, Manifests: []v1.Descriptor{}}
	for _, c := range children {
		idx.Manifests = append(idx.Manifests, v1.Descriptor{MediaType: c.MediaType, Digest: c.Digest, Size: int64(len(c.Body))})
	}
	got, err := s.PutManifest(repo, ManifestPut{MediaType: idx.MediaType, Body: marshal(t, idx), Tags: tags})
	must(t, err)
	return got
}

func descOf(m Manifest) *v1.Descriptor {
	return &v1.Descriptor{MediaType: m.MediaType, Digest: m.Digest, Size: int64(len(m.Body))}
}

func exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := statFile(path)
	return err == nil
}
