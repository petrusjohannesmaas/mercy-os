package storage

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/opencontainers/go-digest"
)

func statFile(p string) (os.FileInfo, error) { return os.Stat(p) }

func TestCheckName(t *testing.T) {
	good := []string{"a", "mercy", "mercy/base", "a.b/c_d/e-f", "a__b", "a--b", "0/1"}
	for _, n := range good {
		if err := checkName(n); err != nil {
			t.Errorf("%q should be valid: %v", n, err)
		}
	}
	bad := []string{"", "..", "../x", "a/../b", "/a", "a/", "a//b", "A", "a/B", "_blobs", "a/_tags", ".", "a/./b",
		"a.", ".a", "a b", "a\\b", "a/b\n", "ünï", strings.Repeat("a", 256), "a%2e%2e/b"}
	for _, n := range bad {
		if err := checkName(n); !errors.Is(err, ErrNameInvalid) {
			t.Errorf("%q should be invalid, got %v", n, err)
		}
	}
	if err := checkName(strings.Repeat("a", 255)); err != nil {
		t.Errorf("255 bytes should be valid: %v", err)
	}
}

func TestCheckTag(t *testing.T) {
	for _, tag := range []string{"latest", "v1.0", "_x", "A-b_c.d", strings.Repeat("a", 128)} {
		if err := checkTag(tag); err != nil {
			t.Errorf("%q should be valid: %v", tag, err)
		}
	}
	for _, tag := range []string{"", ".x", "-x", "a/b", "../x", "a:b", "a b", strings.Repeat("a", 129), "a\n"} {
		if err := checkTag(tag); !errors.Is(err, ErrTagInvalid) {
			t.Errorf("%q should be invalid, got %v", tag, err)
		}
	}
}

func TestCheckDigest(t *testing.T) {
	good := digest.FromString("x")
	if err := checkDigest(good); err != nil {
		t.Fatal(err)
	}
	if err := checkDigest(digest.SHA512.FromString("x")); err != nil {
		t.Fatal(err)
	}
	bad := []digest.Digest{"", "sha256:abc", "md5:" + digest.Digest(strings.Repeat("a", 32)),
		"sha384:" + digest.Digest(strings.Repeat("a", 96)),
		"sha256:" + digest.Digest(strings.ToUpper(good.Encoded())),
		"sha256:../../" + digest.Digest(strings.Repeat("a", 52))}
	for _, d := range bad {
		if err := checkDigest(d); !errors.Is(err, ErrDigestInvalid) {
			t.Errorf("%q should be invalid, got %v", d, err)
		}
	}
}

// Hostile names must be refused by every method and never touch a file outside the root.
func TestPathTraversalNames(t *testing.T) {
	parent := t.TempDir()
	root := filepath.Join(parent, "root")
	s := openAt(t, root, Options{})
	d := digest.FromString("x")
	evil := "../../escape"

	checks := map[string]error{}
	_, err := s.Tags(evil)
	checks["Tags"] = err
	_, err = s.Manifest(evil, "latest")
	checks["Manifest"] = err
	_, err = s.Manifest("ok", "../../x")
	checks["ManifestTag"] = err
	_, err = s.PutManifest(evil, ManifestPut{})
	checks["PutManifest"] = err
	checks["DeleteManifest"] = s.DeleteManifest(evil, d)
	checks["DeleteTag"] = s.DeleteTag(evil, "x")
	_, err = s.Referrers(evil, d)
	checks["Referrers"] = err
	_, err = s.OpenBlob(evil, d)
	checks["OpenBlob"] = err
	checks["MountBlob"] = s.MountBlob("ok", evil, d)
	checks["DeleteBlob"] = s.DeleteBlob(evil, d)
	_, err = s.StartUpload(evil, "")
	checks["StartUpload"] = err
	for name, err := range checks {
		if err == nil {
			t.Errorf("%s accepted a hostile name", name)
		}
	}
	if err := s.DeleteTag("ok", "../../x"); !errors.Is(err, ErrTagInvalid) {
		t.Errorf("DeleteTag with a hostile tag: %v", err)
	}

	id, err := s.StartUpload("ok", "")
	must(t, err)
	for _, bad := range []string{"../" + id, "..", id + "/../..", "", "ABC", strings.ToUpper(id)} {
		if _, err := s.UploadSize("ok", bad); !errors.Is(err, ErrUploadUnknown) {
			t.Errorf("upload id %q: %v", bad, err)
		}
		if err := s.CancelUpload("ok", bad); !errors.Is(err, ErrUploadUnknown) {
			t.Errorf("cancel id %q: %v", bad, err)
		}
	}
	entries, err := os.ReadDir(parent)
	must(t, err)
	if len(entries) != 1 {
		t.Errorf("something was created beside the root: %v", entries)
	}
}
