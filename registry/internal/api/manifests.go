package api

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/opencontainers/go-digest"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/petrusjohannesmaas/mercy-os/registry/internal/storage"
)

const maxManifestSize = 4 << 20

func manifestPath(name string, d digest.Digest) string {
	return "/v2/" + name + "/manifests/" + d.String()
}

// isDigest tells a digest reference from a tag. A tag never holds a colon.
func isDigest(ref string) bool { return strings.Contains(ref, ":") }

func (s *Server) manifest(w http.ResponseWriter, r *http.Request, rt route) {
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		s.getManifest(w, r, rt)
	case http.MethodPut:
		s.putManifest(w, r, rt)
	case http.MethodDelete:
		s.deleteManifest(w, r, rt)
	default:
		methodNotAllowed(w, "GET, HEAD, PUT, DELETE")
	}
}

func (s *Server) getManifest(w http.ResponseWriter, r *http.Request, rt route) {
	m, err := s.store.Manifest(rt.name, rt.ref)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Docker-Content-Digest", m.Digest.String())
	w.Header().Set("Content-Type", m.MediaType)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(m.Body))
}

func (s *Server) putManifest(w http.ResponseWriter, r *http.Request, rt route) {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || (mediaType != v1.MediaTypeImageManifest && mediaType != v1.MediaTypeImageIndex) {
		s.fail(w, r, fmt.Errorf("%w: use %s or %s", errUnsupportedType, v1.MediaTypeImageManifest, v1.MediaTypeImageIndex))
		return
	}
	body, err := readLimited(r.Body, maxManifestSize)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	put := storage.ManifestPut{MediaType: mediaType, Body: body}
	if isDigest(rt.ref) {
		put.Digest = digest.Digest(rt.ref)
		put.Tags = r.URL.Query()["tag"]
	} else {
		put.Tags = []string{rt.ref}
	}
	m, err := s.store.PutManifest(rt.name, put)
	if errors.Is(err, storage.ErrTagInvalid) {
		err = fmt.Errorf("%w: %v", storage.ErrManifestInvalid, err)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	h := w.Header()
	h.Set("Location", manifestPath(rt.name, m.Digest))
	h.Set("Docker-Content-Digest", m.Digest.String())
	if isDigest(rt.ref) {
		for _, tag := range put.Tags {
			h.Add("OCI-Tag", tag)
		}
	}
	if m.Content.Subject != nil {
		h.Set("OCI-Subject", m.Content.Subject.Digest.String())
	}
	w.WriteHeader(http.StatusCreated)
}

func (s *Server) deleteManifest(w http.ResponseWriter, r *http.Request, rt route) {
	var err error
	if isDigest(rt.ref) {
		err = s.store.DeleteManifest(rt.name, digest.Digest(rt.ref))
	} else {
		err = s.store.DeleteTag(rt.name, rt.ref)
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusAccepted)
}

// readLimited reads at most max bytes and fails with ErrTooLarge when there is more.
func readLimited(r io.Reader, max int64) ([]byte, error) {
	body, err := io.ReadAll(io.LimitReader(r, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > max {
		return nil, fmt.Errorf("%w: a manifest may be at most %d bytes", storage.ErrTooLarge, max)
	}
	return body, nil
}
