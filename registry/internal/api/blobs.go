package api

import (
	"net/http"

	"github.com/opencontainers/go-digest"
)

func blobPath(name string, d digest.Digest) string {
	return "/v2/" + name + "/blobs/" + d.String()
}

func (s *Server) blob(w http.ResponseWriter, r *http.Request, rt route) {
	d := digest.Digest(rt.ref)
	switch r.Method {
	case http.MethodGet, http.MethodHead:
		s.serveBlob(w, r, rt.name, d)
	case http.MethodDelete:
		if err := s.store.DeleteBlob(rt.name, d); err != nil {
			s.fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusAccepted)
	default:
		methodNotAllowed(w, "GET, HEAD, DELETE")
	}
}

func (s *Server) serveBlob(w http.ResponseWriter, r *http.Request, name string, d digest.Digest) {
	blob, err := s.store.OpenBlob(name, d)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	defer blob.Close()
	h := w.Header()
	h.Set("Docker-Content-Digest", d.String())
	h.Set("Content-Type", "application/octet-stream")
	h.Set("X-Content-Type-Options", "nosniff")
	// The embedded file, not the Blob, goes to ServeContent so the copy can use sendfile.
	http.ServeContent(w, r, "", blob.Modified, blob.ReadSeekCloser)
}
