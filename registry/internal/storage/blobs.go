package storage

import (
	"errors"
	"os"

	"github.com/opencontainers/go-digest"
)

func (f *FS) OpenBlob(repo string, d digest.Digest) (*Blob, error) {
	if err := checkName(repo); err != nil {
		return nil, err
	}
	if err := checkDigest(d); err != nil {
		return nil, err
	}
	// The link is what makes a blob visible to this repository.
	if !f.hasLink(repo, blobsDir, d) {
		return nil, ErrBlobUnknown
	}
	file, err := os.Open(f.blobPath(d))
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrBlobUnknown
	}
	if err != nil {
		return nil, err
	}
	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, err
	}
	return &Blob{ReadSeekCloser: file, Size: info.Size(), Modified: info.ModTime()}, nil
}

func (f *FS) MountBlob(repo, from string, d digest.Digest) error {
	if err := checkName(repo); err != nil {
		return err
	}
	if err := checkName(from); err != nil {
		return err
	}
	if err := checkDigest(d); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.hasLink(from, blobsDir, d) {
		return ErrBlobUnknown
	}
	if _, err := os.Stat(f.blobPath(d)); err != nil {
		return ErrBlobUnknown
	}
	return f.writeFile(f.linkPath(repo, blobsDir, d), nil)
}

// DeleteBlob removes the repository's link. The bytes stay until garbage collection.
func (f *FS) DeleteBlob(repo string, d digest.Digest) error {
	if err := checkName(repo); err != nil {
		return err
	}
	if err := checkDigest(d); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.hasLink(repo, blobsDir, d) {
		return ErrBlobUnknown
	}
	used, err := f.usedByManifest(repo, d)
	if err != nil {
		return err
	}
	if used {
		return ErrInUse
	}
	return removeFile(f.linkPath(repo, blobsDir, d))
}
