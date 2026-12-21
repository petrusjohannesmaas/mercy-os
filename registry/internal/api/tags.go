package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"

	"github.com/opencontainers/go-digest"
	"github.com/opencontainers/image-spec/specs-go"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"
)

func (s *Server) tags(w http.ResponseWriter, r *http.Request, rt route) {
	if !isRead(r.Method) {
		methodNotAllowed(w, "GET, HEAD")
		return
	}
	q := r.URL.Query()
	limit := -1
	if v := q.Get("n"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			s.fail(w, r, errBadPagination)
			return
		}
		limit = n
	}
	all, err := s.store.Tags(rt.name)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	names := []string{} // never null in the JSON
	last := q.Get("last")
	for _, t := range all {
		if t.Name > last {
			names = append(names, t.Name)
		}
	}
	if limit >= 0 && len(names) > limit {
		names = names[:limit]
		if limit > 0 {
			next := fmt.Sprintf("/v2/%s/tags/list?last=%s&n=%d", rt.name, url.QueryEscape(names[limit-1]), limit)
			w.Header().Set("Link", "<"+next+`>; rel="next"`)
		}
	}
	writeJSON(w, "application/json", map[string]any{"name": rt.name, "tags": names})
}

func (s *Server) referrers(w http.ResponseWriter, r *http.Request, rt route) {
	if !isRead(r.Method) {
		methodNotAllowed(w, "GET, HEAD")
		return
	}
	list, err := s.store.Referrers(rt.name, digest.Digest(rt.ref))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if want := r.URL.Query().Get("artifactType"); want != "" {
		kept := []v1.Descriptor{}
		for _, d := range list {
			if d.ArtifactType == want {
				kept = append(kept, d)
			}
		}
		list = kept
		w.Header().Set("OCI-Filters-Applied", "artifactType")
	}
	if list == nil {
		list = []v1.Descriptor{}
	}
	writeJSON(w, v1.MediaTypeImageIndex, v1.Index{
		Versioned: specs.Versioned{SchemaVersion: 2},
		MediaType: v1.MediaTypeImageIndex,
		Manifests: list,
	})
}

func writeJSON(w http.ResponseWriter, contentType string, v any) {
	w.Header().Set("Content-Type", contentType)
	json.NewEncoder(w).Encode(v)
}
