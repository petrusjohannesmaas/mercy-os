package ui

import (
	"mime"
	"net/http"
	"strings"

	"github.com/opencontainers/go-digest"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/petrusjohannesmaas/mercy-os/registry/internal/storage"
)

// download serves one file of a manifest. The address is <name>@<manifest digest>/<file digest>.
// Only a file the manifest lists can be fetched, so the page cannot be used to read any other
// blob of the repository.
func (s *server) download(w http.ResponseWriter, r *http.Request, rest string) error {
	// The repository name holds no "@", so the first one splits it from the digests.
	repo, digests, ok := strings.Cut(rest, "@")
	if !ok {
		return errNotFound
	}
	manifestText, fileText, ok := strings.Cut(digests, "/")
	if !ok {
		return errNotFound
	}
	manifestDigest, err := digest.Parse(manifestText)
	if err != nil {
		return errNotFound
	}
	fileDigest, err := digest.Parse(fileText)
	if err != nil {
		return errNotFound
	}

	m, err := s.store.Manifest(repo, manifestDigest.String())
	if err != nil {
		return err
	}
	file, ok := findFile(m.Content, fileDigest)
	if !ok {
		return errNotFound
	}
	blob, err := s.store.OpenBlob(repo, fileDigest)
	if err != nil {
		return err
	}
	defer blob.Close()

	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	name := downloadName(file.Annotations[v1.AnnotationTitle], fileDigest)
	if disposition := mime.FormatMediaType("attachment", map[string]string{"filename": name}); disposition != "" {
		h.Set("Content-Disposition", disposition)
	} else {
		h.Set("Content-Disposition", "attachment")
	}
	// ServeContent answers Range and HEAD requests. Setting the type above stops it guessing.
	http.ServeContent(w, r, "", blob.Modified, blob)
	return nil
}

// findFile returns the config or layer of the manifest with this digest. The empty config
// is not a file.
func findFile(c storage.Content, d digest.Digest) (v1.Descriptor, bool) {
	if config := realConfig(c); config != nil && config.Digest == d {
		return *config, true
	}
	for _, l := range c.Layers {
		if l.Digest == d {
			return l, true
		}
	}
	return v1.Descriptor{}, false
}
