// Package api serves the OCI distribution API over a storage.Store.
package api

import (
	"io"
	"log/slog"
	"net/http"

	"github.com/petrusjohannesmaas/mercy-os/registry/internal/storage"
)

// Options configure New. Without credentials every write is refused.
type Options struct {
	Store       storage.Store
	Credentials *Credentials
	Logger      *slog.Logger // for unexpected errors, nil discards them
}

// Server is the handler for everything under /v2/.
type Server struct {
	store storage.Store
	creds *Credentials
	log   *slog.Logger
}

func New(o Options) *Server {
	log := o.Logger
	if log == nil {
		log = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return &Server{store: o.Store, creds: o.Credentials, log: log}
}

// ServeHTTP does its own routing, because http.ServeMux redirects paths that hold ".." and we
// want to answer them with NAME_INVALID.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	rt := parseRoute(r.URL.Path)
	info := infoFrom(r.Context())
	info.repo, info.ref = rt.name, rt.ref

	if !s.authorize(w, r, info) {
		return
	}
	switch rt.kind {
	case kindBase:
		s.base(w, r)
	case kindBlob:
		s.blob(w, r, rt)
	case kindUploadStart:
		s.startUpload(w, r, rt)
	case kindUpload:
		s.upload(w, r, rt)
	case kindManifest:
		s.manifest(w, r, rt)
	case kindTags:
		s.tags(w, r, rt)
	case kindReferrers:
		s.referrers(w, r, rt)
	default:
		notFound(w)
	}
}

// base answers GET /v2/. It also sends the Basic challenge, because skopeo and podman only
// send a password after they have seen one on this reply.
func (s *Server) base(w http.ResponseWriter, r *http.Request) {
	if !isRead(r.Method) {
		methodNotAllowed(w, "GET, HEAD")
		return
	}
	challenge(w)
	w.Header().Set("Docker-Distribution-API-Version", "registry/2.0")
	w.Header().Set("Content-Type", "application/json")
	w.Write([]byte("{}\n"))
}
