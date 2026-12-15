package storage

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	v1 "github.com/opencontainers/image-spec/specs-go/v1"
)

// These tests damage files behind the store's back, as a failing disk would.

func TestPushingAgainRepairsADamagedBlob(t *testing.T) {
	s := newFS(t, Options{})
	d := putBlob(t, s, "a", []byte("whole file"))
	must(t, os.WriteFile(s.blobPath(d), []byte("who"), 0o644))
	putBlob(t, s, "a", []byte("whole file"))
	got, err := os.ReadFile(s.blobPath(d))
	must(t, err)
	if string(got) != "whole file" {
		t.Fatalf("still damaged: %q", got)
	}
}

func TestPushingAgainRepairsADamagedManifest(t *testing.T) {
	s := newFS(t, Options{})
	m := pushImage(t, s, "a", []string{"1"}, nil, "", "layer")
	must(t, os.WriteFile(s.blobPath(m.Digest), []byte("{"), 0o644))
	pushImage(t, s, "a", []string{"1"}, nil, "", "layer")
	got, err := s.Manifest("a", "1")
	must(t, err)
	if !bytes.Equal(got.Body, m.Body) {
		t.Fatal("still damaged")
	}
}

func TestNothingIsDeletedWhileAManifestCannotBeRead(t *testing.T) {
	s := newFS(t, Options{})
	m := pushImage(t, s, "a", []string{"1"}, nil, "", "layer")
	layer := m.Content.Layers[0].Digest
	must(t, os.WriteFile(s.blobPath(m.Digest), []byte("{"), 0o644))
	if err := s.DeleteBlob("a", layer); err == nil {
		t.Fatal("deleted a layer the damaged manifest may need")
	}
	// The damaged manifest itself can go, and that unblocks the rest.
	must(t, s.DeleteManifest("a", m.Digest))
	must(t, s.DeleteBlob("a", layer))
}

func TestDeclaredSizeMustMatch(t *testing.T) {
	s := newFS(t, Options{})
	m := pushImage(t, s, "a", nil, nil, "", "layer")
	lie := v1.Manifest{MediaType: m.MediaType, Config: *m.Content.Config, Layers: m.Content.Layers}
	lie.SchemaVersion = 2
	lie.Layers[0].Size = 2_000_000_000
	_, err := s.PutManifest("a", ManifestPut{MediaType: m.MediaType, Body: marshal(t, lie)})
	if !errors.Is(err, ErrManifestInvalid) {
		t.Fatalf("got %v", err)
	}
}

func TestManifestIsRefusedWhenTheDiskIsFull(t *testing.T) {
	s := newFS(t, Options{MinFree: 100})
	m := pushImage(t, s, "a", nil, nil, "", "layer")
	s.free = func() (int64, error) { return 50, nil }
	_, err := s.PutManifest("a", ManifestPut{MediaType: m.MediaType, Body: m.Body, Tags: []string{"1"}})
	if !errors.Is(err, ErrDiskFull) {
		t.Fatalf("got %v", err)
	}
}

func TestOpenRemovesTemporaryFilesFromACrash(t *testing.T) {
	root := t.TempDir()
	s := openAt(t, root, Options{})
	d := putBlob(t, s, "a", []byte("x"))
	left := filepath.Join(filepath.Dir(s.blobPath(d)), ".tmp-123")
	must(t, os.WriteFile(left, []byte("half"), 0o644))
	must(t, s.Close())
	s = openAt(t, root, Options{})
	if exists(t, left) {
		t.Fatal("the temporary file is still there")
	}
	if !exists(t, s.blobPath(d)) {
		t.Fatal("a real file was removed")
	}
}
