package storage

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"
)

func TestGCRemovesDeletedContentForReal(t *testing.T) {
	clk := newClock()
	s := newFS(t, Options{Now: clk.Now})
	m := pushImage(t, s, "a", []string{"latest"}, nil, "", "the layer")
	layer, config := m.Content.Layers[0].Digest, m.Content.Config.Digest
	keep := pushImage(t, s, "a", []string{"keep"}, nil, "", "kept layer")

	// Nothing is garbage yet.
	res, err := s.CollectGarbage(GCOptions{})
	must(t, err)
	if res != (GCResult{}) {
		t.Fatalf("removed live data: %+v", res)
	}

	must(t, s.DeleteManifest("a", m.Digest))
	for _, d := range []digest.Digest{layer, config, m.Digest} {
		if !exists(t, s.blobPath(d)) {
			t.Fatalf("a delete must not remove bytes: %s", d)
		}
	}
	res, err = s.CollectGarbage(GCOptions{})
	must(t, err)
	wantBytes := int64(len("the layer")+len(m.Body)) + int64(len(`{"layers":"the layer"}`))
	if res.Blobs != 3 || res.Manifests != 0 || res.Bytes != wantBytes {
		t.Fatalf("%+v, want 3 blobs and %d bytes", res, wantBytes)
	}
	for _, d := range []digest.Digest{layer, config, m.Digest} {
		if exists(t, s.blobPath(d)) {
			t.Errorf("bytes still on disk: %s", d)
		}
	}
	if _, err := s.OpenBlob("a", layer); !errors.Is(err, ErrBlobUnknown) {
		t.Errorf("got %v", err)
	}
	if _, err := s.Manifest("a", "keep"); err != nil {
		t.Errorf("the kept image is damaged: %v", err)
	}
	readBlob(t, s, "a", keep.Content.Layers[0].Digest)
}

func TestGCKeepsBytesAnotherRepositoryLinks(t *testing.T) {
	s := newFS(t, Options{})
	pushImage(t, s, "a", []string{"x"}, nil, "", "shared layer")
	b := pushImage(t, s, "b", []string{"x"}, nil, "", "shared layer")
	a, _ := s.Manifest("a", "x")
	if a.Digest != b.Digest {
		t.Fatal("test needs identical manifests")
	}
	must(t, s.DeleteManifest("a", a.Digest))
	res, err := s.CollectGarbage(GCOptions{})
	must(t, err)
	if res.Blobs != 0 {
		t.Fatalf("removed bytes still linked by b: %+v", res)
	}
	if _, err := s.Manifest("b", "x"); err != nil {
		t.Fatal(err)
	}
	readBlob(t, s, "b", b.Content.Layers[0].Digest)
	if _, err := s.OpenBlob("a", b.Content.Layers[0].Digest); !errors.Is(err, ErrBlobUnknown) {
		t.Fatalf("a still sees the blob: %v", err)
	}
}

func TestGCRemovesUnreferencedBlobsButNotReferencedOnes(t *testing.T) {
	s := newFS(t, Options{})
	m := pushImage(t, s, "a", []string{"x"}, nil, "", "used")
	orphan := putBlob(t, s, "a", []byte("pushed but never used"))
	res, err := s.CollectGarbage(GCOptions{})
	must(t, err)
	if res.Blobs != 1 {
		t.Fatalf("%+v", res)
	}
	if exists(t, s.blobPath(orphan)) {
		t.Fatal("orphan bytes remain")
	}
	readBlob(t, s, "a", m.Content.Layers[0].Digest)
}

func TestGCGracePeriod(t *testing.T) {
	clk := newClock()
	s := newFS(t, Options{Now: clk.Now})
	d := putBlob(t, s, "a", []byte("waiting for its manifest"))

	clk.Add(30 * time.Minute)
	res, err := s.CollectGarbage(GCOptions{Grace: time.Hour})
	must(t, err)
	if res.Blobs != 0 || !exists(t, s.blobPath(d)) {
		t.Fatalf("grace ignored: %+v", res)
	}

	// Uploading the same bytes again refreshes the link, so the grace starts over.
	clk.Add(40 * time.Minute) // 70 minutes after the first upload
	putBlob(t, s, "a", []byte("waiting for its manifest"))
	res, err = s.CollectGarbage(GCOptions{Grace: time.Hour})
	must(t, err)
	if res.Blobs != 0 || !exists(t, s.blobPath(d)) {
		t.Fatalf("the refreshed link was collected: %+v", res)
	}

	clk.Add(2 * time.Hour)
	res, err = s.CollectGarbage(GCOptions{Grace: time.Hour})
	must(t, err)
	if res.Blobs != 1 || exists(t, s.blobPath(d)) {
		t.Fatalf("expired blob kept: %+v", res)
	}
}

func TestGCStopsOnACorruptManifest(t *testing.T) {
	s := newFS(t, Options{})
	garbage := pushImage(t, s, "a", []string{"x"}, nil, "", "garbage layer")
	must(t, s.DeleteManifest("a", garbage.Digest))
	bad := pushImage(t, s, "b/c", []string{"x"}, nil, "", "other")

	check := func(why string) {
		t.Helper()
		_, err := s.CollectGarbage(GCOptions{Untagged: true})
		if err == nil {
			t.Fatalf("%s: GC went ahead", why)
		}
		for _, d := range []digest.Digest{garbage.Digest, garbage.Content.Layers[0].Digest, bad.Digest} {
			if d == bad.Digest && why == "missing" {
				continue
			}
			if !exists(t, s.blobPath(d)) {
				t.Fatalf("%s: deleted %s before stopping", why, d)
			}
		}
	}
	must(t, os.WriteFile(s.blobPath(bad.Digest), []byte("{not json"), 0o644))
	check("corrupt")
	must(t, os.Remove(s.blobPath(bad.Digest)))
	check("missing")
}

func TestGCStopsOnADamagedTag(t *testing.T) {
	s := newFS(t, Options{})
	m := pushImage(t, s, "a", []string{"x"}, nil, "", "l")
	junk := putBlob(t, s, "a", []byte("junk"))
	must(t, os.WriteFile(s.tagPath("a", "x"), []byte("garbage"), 0o644))
	if _, err := s.CollectGarbage(GCOptions{}); err == nil {
		t.Fatal("GC went ahead")
	}
	if !exists(t, s.blobPath(junk)) || !exists(t, s.blobPath(m.Digest)) {
		t.Fatal("something was deleted")
	}
}

func TestGCUntaggedKeepsChildrenAndReferrers(t *testing.T) {
	s := newFS(t, Options{})
	// A tagged index with two untagged children.
	c1 := pushImage(t, s, "a", nil, nil, "", "amd64")
	c2 := pushImage(t, s, "a", nil, nil, "", "arm64")
	idx := pushIndex(t, s, "a", []string{"multi"}, c1, c2)
	// A signature on a child, and a signature on that signature. Neither has a tag.
	sig := pushImage(t, s, "a", nil, descOf(c1), "application/vnd.example.sig", "sig")
	sigOfSig := pushImage(t, s, "a", nil, descOf(sig), "application/vnd.example.sig", "sig of sig")
	// A signature on a tagged image, and the tagged image itself.
	tagged := pushImage(t, s, "a", []string{"v2"}, nil, "", "v2 layer")
	sigTagged := pushImage(t, s, "a", nil, descOf(tagged), "application/vnd.example.sig", "sig v2")
	// Old versions nobody needs, one of them with a signature that goes with it.
	old := pushImage(t, s, "a", []string{"latest"}, nil, "", "old")
	pushImage(t, s, "a", []string{"latest"}, nil, "", "new")
	oldSig := pushImage(t, s, "a", nil, descOf(old), "application/vnd.example.sig", "old sig")
	stray := pushImage(t, s, "a", nil, nil, "", "stray")
	// Another repository is untouched.
	otherStray := pushImage(t, s, "b", nil, nil, "", "stray in b")

	// Without Untagged nothing is removed.
	res, err := s.CollectGarbage(GCOptions{})
	must(t, err)
	if res.Manifests != 0 || res.Blobs != 0 {
		t.Fatalf("%+v", res)
	}

	res, err = s.CollectGarbage(GCOptions{Untagged: true})
	must(t, err)
	// old, oldSig and stray in a, otherStray in b.
	if res.Manifests != 4 {
		t.Fatalf("removed %d manifests, want 4", res.Manifests)
	}
	for _, m := range []Manifest{c1, c2, idx, sig, sigOfSig, tagged, sigTagged} {
		if _, err := s.Manifest("a", m.Digest.String()); err != nil {
			t.Errorf("a needed manifest was removed: %v", err)
		}
		if !exists(t, s.blobPath(m.Digest)) {
			t.Errorf("bytes of a needed manifest are gone")
		}
		for _, l := range m.Content.Layers {
			readBlob(t, s, "a", l.Digest)
		}
	}
	for _, c := range []struct {
		repo string
		m    Manifest
	}{{"a", old}, {"a", oldSig}, {"a", stray}, {"b", otherStray}} {
		if _, err := s.Manifest(c.repo, c.m.Digest.String()); !errors.Is(err, ErrManifestUnknown) {
			t.Errorf("unneeded manifest kept: %v", err)
		}
		if exists(t, s.blobPath(c.m.Digest)) || exists(t, s.blobPath(c.m.Content.Layers[0].Digest)) {
			t.Errorf("bytes of an unneeded manifest remain")
		}
	}
	got, _ := s.Manifest("a", "latest")
	if len(got.Content.Layers) != 1 || string(got.Body) == string(old.Body) {
		t.Errorf("the current latest was damaged")
	}
}

func TestGCUntaggedRespectsGrace(t *testing.T) {
	clk := newClock()
	s := newFS(t, Options{Now: clk.Now})
	young := pushImage(t, s, "a", nil, nil, "", "young")
	clk.Add(2 * time.Hour)
	youngerStill := pushImage(t, s, "a", nil, nil, "", "recent")

	res, err := s.CollectGarbage(GCOptions{Untagged: true, Grace: time.Hour})
	must(t, err)
	if res.Manifests != 1 {
		t.Fatalf("%+v", res)
	}
	if _, err := s.Manifest("a", young.Digest.String()); !errors.Is(err, ErrManifestUnknown) {
		t.Errorf("old untagged manifest kept: %v", err)
	}
	if _, err := s.Manifest("a", youngerStill.Digest.String()); err != nil {
		t.Errorf("recent manifest removed: %v", err)
	}
}

func TestGCNestedRepositories(t *testing.T) {
	s := newFS(t, Options{})
	pushImage(t, s, "mercy", []string{"a"}, nil, "", "parent")
	pushImage(t, s, "mercy/base", []string{"a"}, nil, "", "child")
	gone := pushImage(t, s, "mercy/base", nil, nil, "", "child stray")
	res, err := s.CollectGarbage(GCOptions{Untagged: true})
	must(t, err)
	if res.Manifests != 1 {
		t.Fatalf("%+v", res)
	}
	if exists(t, s.blobPath(gone.Digest)) {
		t.Fatal("stray bytes remain")
	}
	for _, r := range []string{"mercy", "mercy/base"} {
		m, err := s.Manifest(r, "a")
		must(t, err)
		readBlob(t, s, r, m.Content.Layers[0].Digest)
	}
}

func TestGCCleansEmptyPrefixFolders(t *testing.T) {
	s := newFS(t, Options{})
	putBlob(t, s, "a", []byte("orphan"))
	_, err := s.CollectGarbage(GCOptions{})
	must(t, err)
	var left []string
	filepath.WalkDir(filepath.Join(s.root, "blobs"), func(p string, e os.DirEntry, err error) error {
		if err == nil && p != filepath.Join(s.root, "blobs") {
			left = append(left, strings.TrimPrefix(p, s.root))
		}
		return nil
	})
	for _, p := range left {
		if strings.Count(p, "/") >= 3 {
			t.Errorf("empty prefix folder remains: %s", p)
		}
	}
}
