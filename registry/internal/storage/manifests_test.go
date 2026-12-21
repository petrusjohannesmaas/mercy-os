package storage

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/opencontainers/go-digest"
	specs "github.com/opencontainers/image-spec/specs-go"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"
)

func TestPutAndGetManifest(t *testing.T) {
	s := newFS(t, Options{})
	m := pushImage(t, s, "mercy/base", []string{"latest", "v1"}, nil, "", "layer one", "layer two")

	for _, ref := range []string{"latest", "v1", m.Digest.String()} {
		got, err := s.Manifest("mercy/base", ref)
		must(t, err)
		if got.Digest != m.Digest || string(got.Body) != string(m.Body) || got.MediaType != v1.MediaTypeImageManifest {
			t.Fatalf("%s: %+v", ref, got)
		}
		if len(got.Content.Layers) != 2 || got.Content.Config == nil {
			t.Fatalf("%s: content %+v", ref, got.Content)
		}
	}
	tags, err := s.Tags("mercy/base")
	must(t, err)
	if len(tags) != 2 || tags[0].Name != "latest" || tags[1].Name != "v1" || tags[0].Digest != m.Digest || tags[0].Updated.IsZero() {
		t.Fatalf("%+v", tags)
	}
	if _, err := s.Manifest("mercy/base", "nope"); !errors.Is(err, ErrManifestUnknown) {
		t.Fatalf("got %v", err)
	}
	if _, err := s.Manifest("mercy/base", digest.FromString("x").String()); !errors.Is(err, ErrManifestUnknown) {
		t.Fatalf("got %v", err)
	}
	if _, err := s.Manifest("mercy/base", "sha1:abc"); !errors.Is(err, ErrDigestInvalid) {
		t.Fatalf("got %v", err)
	}
	if _, err := s.Manifest("other", m.Digest.String()); !errors.Is(err, ErrManifestUnknown) {
		t.Fatalf("another repository sees the manifest: %v", err)
	}
}

func TestPushByDigest(t *testing.T) {
	s := newFS(t, Options{})
	m := pushImage(t, s, "a", nil, nil, "", "l")
	again, err := s.PutManifest("a", ManifestPut{MediaType: m.MediaType, Body: m.Body, Digest: m.Digest})
	must(t, err)
	if again.Digest != m.Digest {
		t.Fatal("digest changed")
	}
	_, err = s.PutManifest("a", ManifestPut{MediaType: m.MediaType, Body: m.Body, Digest: digest.FromString("other")})
	if !errors.Is(err, ErrDigestInvalid) {
		t.Fatalf("got %v", err)
	}
	// A sha512 digest is honoured.
	d512 := digest.SHA512.FromBytes(m.Body)
	got, err := s.PutManifest("a", ManifestPut{MediaType: m.MediaType, Body: m.Body, Digest: d512})
	must(t, err)
	if got.Digest != d512 {
		t.Fatalf("got %s", got.Digest)
	}
	if _, err := s.Manifest("a", d512.String()); err != nil {
		t.Fatal(err)
	}
}

func TestManifestIsRefusedWhenInvalid(t *testing.T) {
	s := newFS(t, Options{})
	layer := []byte("layer")
	config := []byte("{}")
	putBlob(t, s, "a", layer)
	putBlob(t, s, "a", config)
	cfg := blobDesc(v1.MediaTypeImageConfig, config)
	lay := blobDesc(v1.MediaTypeImageLayer, layer)
	ver := specs.Versioned{SchemaVersion: 2}
	img := func(m v1.Manifest) []byte { return marshal(t, m) }
	good := v1.Manifest{Versioned: ver, Config: cfg, Layers: []v1.Descriptor{lay}}

	missingLayer := good
	missingLayer.Layers = []v1.Descriptor{blobDesc(v1.MediaTypeImageLayer, []byte("never pushed"))}
	missingConfig := good
	missingConfig.Config = blobDesc(v1.MediaTypeImageConfig, []byte("never pushed"))
	badDigest := good
	badDigest.Layers = []v1.Descriptor{{MediaType: v1.MediaTypeImageLayer, Digest: "sha256:zzz", Size: 1}}
	badAlg := good
	badAlg.Layers = []v1.Descriptor{{MediaType: v1.MediaTypeImageLayer, Digest: digest.Digest("sha1:" + strings.Repeat("a", 40)), Size: 1}}
	badSubject := good
	badSubject.Subject = &v1.Descriptor{Digest: "nonsense"}
	badVersion := good
	badVersion.SchemaVersion = 1
	otherType := good
	otherType.MediaType = v1.MediaTypeImageIndex

	cases := []struct {
		name      string
		mediaType string
		body      []byte
		want      error
	}{
		{"not json", v1.MediaTypeImageManifest, []byte("{nope"), ErrManifestInvalid},
		{"empty body", v1.MediaTypeImageManifest, nil, ErrManifestInvalid},
		{"unsupported media type", "application/vnd.docker.distribution.manifest.v2+json", img(good), ErrManifestInvalid},
		{"media types differ", v1.MediaTypeImageManifest, img(otherType), ErrManifestInvalid},
		{"no config", v1.MediaTypeImageManifest, []byte(`{"schemaVersion":2,"layers":[]}`), ErrManifestInvalid},
		{"image and index fields", v1.MediaTypeImageManifest, []byte(`{"schemaVersion":2,"config":` + string(marshal(t, cfg)) + `,"layers":[],"manifests":[]}`), ErrManifestInvalid},
		{"index with layers", v1.MediaTypeImageIndex, []byte(`{"schemaVersion":2,"layers":[],"manifests":[]}`), ErrManifestInvalid},
		{"bad digest", v1.MediaTypeImageManifest, img(badDigest), ErrManifestInvalid},
		{"sha1 digest", v1.MediaTypeImageManifest, img(badAlg), ErrManifestInvalid},
		{"bad subject", v1.MediaTypeImageManifest, img(badSubject), ErrManifestInvalid},
		{"schema version", v1.MediaTypeImageManifest, img(badVersion), ErrManifestInvalid},
		{"missing layer", v1.MediaTypeImageManifest, img(missingLayer), ErrManifestBlobUnknown},
		{"missing config", v1.MediaTypeImageManifest, img(missingConfig), ErrManifestBlobUnknown},
	}
	for _, c := range cases {
		_, err := s.PutManifest("a", ManifestPut{MediaType: c.mediaType, Body: c.body, Tags: []string{"t"}})
		if !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
		}
	}
	if repos, _ := s.Repositories(); len(repos) != 0 {
		t.Errorf("a refused manifest left a repository: %v", repos)
	}
	if _, err := s.Tags("a"); !errors.Is(err, ErrNameUnknown) {
		t.Errorf("Tags: %v", err)
	}
	if _, err := s.PutManifest("a", ManifestPut{MediaType: v1.MediaTypeImageManifest, Body: img(good), Tags: []string{"bad tag"}}); !errors.Is(err, ErrManifestInvalid) {
		t.Errorf("bad tag: %v", err)
	}
	if _, err := s.PutManifest("a", ManifestPut{MediaType: v1.MediaTypeImageManifest, Body: img(good), Tags: []string{"ok"}}); err != nil {
		t.Errorf("the good manifest was refused: %v", err)
	}
}

func TestBlobFromAnotherRepositoryDoesNotCount(t *testing.T) {
	s := newFS(t, Options{})
	layer := []byte("layer")
	config := []byte("{}")
	putBlob(t, s, "other", layer)
	putBlob(t, s, "other", config)
	m := v1.Manifest{Versioned: specs.Versioned{SchemaVersion: 2}, Config: blobDesc(v1.MediaTypeImageConfig, config),
		Layers: []v1.Descriptor{blobDesc(v1.MediaTypeImageLayer, layer)}}
	_, err := s.PutManifest("a", ManifestPut{MediaType: v1.MediaTypeImageManifest, Body: marshal(t, m)})
	if !errors.Is(err, ErrManifestBlobUnknown) {
		t.Fatalf("got %v", err)
	}
}

func TestNondistributableLayerAndMissingSubject(t *testing.T) {
	s := newFS(t, Options{})
	config := []byte("{}")
	putBlob(t, s, "a", config)
	m := v1.Manifest{Versioned: specs.Versioned{SchemaVersion: 2}, Config: blobDesc(v1.MediaTypeImageConfig, config),
		Layers:  []v1.Descriptor{blobDesc("application/vnd.oci.image.layer.nondistributable.v1.tar+gzip", []byte("foreign"))},
		Subject: &v1.Descriptor{MediaType: v1.MediaTypeImageManifest, Digest: digest.FromString("not here"), Size: 1}}
	_, err := s.PutManifest("a", ManifestPut{MediaType: v1.MediaTypeImageManifest, Body: marshal(t, m)})
	must(t, err)
}

func TestMovingATagKeepsTheOldManifest(t *testing.T) {
	s := newFS(t, Options{})
	v1m := pushImage(t, s, "a", []string{"latest"}, nil, "", "one")
	v2m := pushImage(t, s, "a", []string{"latest"}, nil, "", "two")
	got, _ := s.Manifest("a", "latest")
	if got.Digest != v2m.Digest {
		t.Fatal("tag did not move")
	}
	if _, err := s.Manifest("a", v1m.Digest.String()); err != nil {
		t.Fatalf("old version lost: %v", err)
	}
}

func TestDeleteManifestRemovesItsTags(t *testing.T) {
	s := newFS(t, Options{})
	m := pushImage(t, s, "a", []string{"x", "y"}, nil, "", "one")
	other := pushImage(t, s, "a", []string{"z"}, nil, "", "two")
	must(t, s.DeleteManifest("a", m.Digest))
	for _, ref := range []string{"x", "y", m.Digest.String()} {
		if _, err := s.Manifest("a", ref); !errors.Is(err, ErrManifestUnknown) {
			t.Errorf("%s: %v", ref, err)
		}
	}
	tags, _ := s.Tags("a")
	if len(tags) != 1 || tags[0].Digest != other.Digest {
		t.Fatalf("%+v", tags)
	}
	if err := s.DeleteManifest("a", m.Digest); !errors.Is(err, ErrManifestUnknown) {
		t.Fatalf("second delete: %v", err)
	}
	must(t, s.DeleteManifest("a", other.Digest))
	if _, err := s.Tags("a"); !errors.Is(err, ErrNameUnknown) {
		t.Fatalf("a repository without manifests has no tags: %v", err)
	}
}

func TestDeleteTag(t *testing.T) {
	s := newFS(t, Options{})
	m := pushImage(t, s, "a", []string{"x"}, nil, "", "one")
	must(t, s.DeleteTag("a", "x"))
	if err := s.DeleteTag("a", "x"); !errors.Is(err, ErrManifestUnknown) {
		t.Fatalf("got %v", err)
	}
	if _, err := s.Manifest("a", m.Digest.String()); err != nil {
		t.Fatalf("manifest lost with its tag: %v", err)
	}
	tags, err := s.Tags("a")
	must(t, err)
	if len(tags) != 0 {
		t.Fatalf("%+v", tags)
	}
}

func TestInUseBlobsAndManifestsCannotBeDeleted(t *testing.T) {
	s := newFS(t, Options{})
	child := pushImage(t, s, "a", nil, nil, "", "child")
	idx := pushIndex(t, s, "a", []string{"multi"}, child)

	if err := s.DeleteManifest("a", child.Digest); !errors.Is(err, ErrInUse) {
		t.Fatalf("child manifest: %v", err)
	}
	if err := s.DeleteBlob("a", child.Content.Layers[0].Digest); !errors.Is(err, ErrInUse) {
		t.Fatalf("layer: %v", err)
	}
	if err := s.DeleteBlob("a", child.Content.Config.Digest); !errors.Is(err, ErrInUse) {
		t.Fatalf("config: %v", err)
	}
	must(t, s.DeleteManifest("a", idx.Digest))
	must(t, s.DeleteManifest("a", child.Digest))
	must(t, s.DeleteBlob("a", child.Content.Layers[0].Digest))
}

func TestIndexNeedsItsChildren(t *testing.T) {
	s := newFS(t, Options{})
	idx := v1.Index{Versioned: specs.Versioned{SchemaVersion: 2}, MediaType: v1.MediaTypeImageIndex,
		Manifests: []v1.Descriptor{{MediaType: v1.MediaTypeImageManifest, Digest: digest.FromString("nope"), Size: 1}}}
	_, err := s.PutManifest("a", ManifestPut{MediaType: idx.MediaType, Body: marshal(t, idx)})
	if !errors.Is(err, ErrManifestBlobUnknown) {
		t.Fatalf("got %v", err)
	}
}

func TestRepositoriesNest(t *testing.T) {
	s := newFS(t, Options{})
	pushImage(t, s, "mercy", []string{"a"}, nil, "", "1")
	pushImage(t, s, "mercy/base", []string{"a"}, nil, "", "2")
	pushImage(t, s, "mercy/agents/helper", []string{"a"}, nil, "", "3")
	pushImage(t, s, "mercy-x", []string{"a"}, nil, "", "4")
	putBlob(t, s, "only/blobs", []byte("no manifest here"))
	repos, err := s.Repositories()
	must(t, err)
	want := []string{"mercy", "mercy-x", "mercy/agents/helper", "mercy/base"}
	if strings.Join(repos, ",") != strings.Join(want, ",") {
		t.Fatalf("got %v, want %v", repos, want)
	}
	for _, r := range want {
		tags, err := s.Tags(r)
		must(t, err)
		if len(tags) != 1 {
			t.Errorf("%s: %+v", r, tags)
		}
	}
	if _, err := s.Tags("only/blobs"); !errors.Is(err, ErrNameUnknown) {
		t.Errorf("got %v", err)
	}
	if _, err := s.Tags("mercy/agents"); !errors.Is(err, ErrNameUnknown) {
		t.Errorf("a parent folder is not a repository: %v", err)
	}
}

func TestReferrers(t *testing.T) {
	s := newFS(t, Options{})
	base := pushImage(t, s, "a", []string{"v1"}, nil, "", "base")
	sig := pushImage(t, s, "a", nil, descOf(base), "application/vnd.example.sig", "sig")
	plain := pushImage(t, s, "a", nil, descOf(base), "", "plain")
	pushImage(t, s, "a", nil, nil, "", "unrelated")
	pushImage(t, s, "b", nil, descOf(base), "application/vnd.other", "elsewhere")

	// Give the signature annotations to check they are passed on.
	got, err := s.Referrers("a", base.Digest)
	must(t, err)
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	byDigest := map[digest.Digest]v1.Descriptor{}
	for _, d := range got {
		byDigest[d.Digest] = d
	}
	if d := byDigest[sig.Digest]; d.ArtifactType != "application/vnd.example.sig" || d.Size != int64(len(sig.Body)) || d.MediaType != v1.MediaTypeImageManifest {
		t.Errorf("signature descriptor %+v", d)
	}
	if d := byDigest[plain.Digest]; d.ArtifactType != v1.MediaTypeImageConfig {
		t.Errorf("fallback artifact type %+v", d)
	}
	if got[0].Digest > got[1].Digest {
		t.Errorf("not sorted")
	}

	none, err := s.Referrers("a", digest.FromString("nobody"))
	must(t, err)
	if none == nil || len(none) != 0 {
		t.Errorf("want an empty, non-nil list: %#v", none)
	}
	none, err = s.Referrers("unknown/repo", base.Digest)
	must(t, err)
	if len(none) != 0 {
		t.Errorf("%+v", none)
	}
}

func TestReferrersAnnotationsAndIndexFallback(t *testing.T) {
	s := newFS(t, Options{})
	base := pushImage(t, s, "a", nil, nil, "", "base")
	// An index with a subject and no artifactType has no fallback.
	child := pushImage(t, s, "a", nil, nil, "", "child")
	body := `{"schemaVersion":2,"mediaType":"` + v1.MediaTypeImageIndex + `","manifests":[{"mediaType":"` + child.MediaType +
		`","digest":"` + child.Digest.String() + `","size":` + strconv.Itoa(len(child.Body)) + `}],"subject":{"mediaType":"` + base.MediaType + `","digest":"` +
		base.Digest.String() + `","size":1},"annotations":{"k":"v"}}`
	idx, err := s.PutManifest("a", ManifestPut{MediaType: v1.MediaTypeImageIndex, Body: []byte(body)})
	must(t, err)
	got, err := s.Referrers("a", base.Digest)
	must(t, err)
	if len(got) != 1 || got[0].Digest != idx.Digest || got[0].ArtifactType != "" || got[0].Annotations["k"] != "v" {
		t.Fatalf("%+v", got)
	}
}
