package api

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"

	"github.com/opencontainers/go-digest"
	"github.com/petrusjohannesmaas/mercy-os/registry/internal/storage"
)

var contentRangeRE = regexp.MustCompile(`^([0-9]+)-([0-9]+)$`)

func uploadPath(name, id string) string {
	return "/v2/" + name + "/blobs/uploads/" + id
}

// rangeOf is the Range header of an upload that holds size bytes. An empty upload reports
// 0-0, as other registries do.
func rangeOf(size int64) string {
	if size == 0 {
		return "0-0"
	}
	return "0-" + strconv.FormatInt(size-1, 10)
}

// progress sets the headers that tell a client where an upload stands.
func progress(w http.ResponseWriter, name, id string, size int64) {
	h := w.Header()
	h.Set("Location", uploadPath(name, id))
	h.Set("Range", rangeOf(size))
	h.Set("Docker-Upload-UUID", id)
}

func (s *Server) startUpload(w http.ResponseWriter, r *http.Request, rt route) {
	if r.Method != http.MethodPost {
		methodNotAllowed(w, "POST")
		return
	}
	q := r.URL.Query()
	if s.mount(w, rt.name, q.Get("mount"), q.Get("from")) {
		return
	}
	if d := q.Get("digest"); d != "" {
		s.monolithic(w, r, rt.name, digest.Digest(d))
		return
	}
	id, err := s.store.StartUpload(rt.name, digest.Algorithm(q.Get("digest-algorithm")))
	if err != nil {
		s.fail(w, r, err)
		return
	}
	progress(w, rt.name, id, 0)
	w.WriteHeader(http.StatusAccepted)
}

// mount links a blob from another repository. It reports false when the request is not a
// mount or cannot be one, and the caller then starts a normal upload. A request without
// "from" is never a mount, so a digest cannot be used to find out what other repositories hold.
func (s *Server) mount(w http.ResponseWriter, name, d, from string) bool {
	if d == "" || from == "" {
		return false
	}
	if err := s.store.MountBlob(name, from, digest.Digest(d)); err != nil {
		return false
	}
	created(w, name, digest.Digest(d))
	return true
}

func created(w http.ResponseWriter, name string, d digest.Digest) {
	w.Header().Set("Location", blobPath(name, d))
	w.Header().Set("Docker-Content-Digest", d.String())
	w.WriteHeader(http.StatusCreated)
}

// monolithic stores a whole blob sent in one POST.
func (s *Server) monolithic(w http.ResponseWriter, r *http.Request, name string, d digest.Digest) {
	if err := d.Validate(); err != nil {
		s.fail(w, r, storage.ErrDigestInvalid)
		return
	}
	id, err := s.store.StartUpload(name, d.Algorithm())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	if _, err := s.store.AppendUpload(name, id, -1, r.Body); err != nil {
		s.store.CancelUpload(name, id)
		s.fail(w, r, err)
		return
	}
	if err := s.store.FinishUpload(name, id, d); err != nil {
		s.store.CancelUpload(name, id)
		s.fail(w, r, err)
		return
	}
	created(w, name, d)
}

func (s *Server) upload(w http.ResponseWriter, r *http.Request, rt route) {
	switch r.Method {
	case http.MethodPatch:
		s.patchUpload(w, r, rt)
	case http.MethodPut:
		s.finishUpload(w, r, rt)
	case http.MethodGet:
		size, err := s.store.UploadSize(rt.name, rt.ref)
		if err != nil {
			s.fail(w, r, err)
			return
		}
		progress(w, rt.name, rt.ref, size)
		w.WriteHeader(http.StatusNoContent)
	case http.MethodDelete:
		if err := s.store.CancelUpload(rt.name, rt.ref); err != nil {
			s.fail(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		methodNotAllowed(w, "GET, PATCH, PUT, DELETE")
	}
}

func (s *Server) patchUpload(w http.ResponseWriter, r *http.Request, rt route) {
	size, err := s.appendChunk(r, rt.name, rt.ref)
	if err != nil {
		if errors.Is(err, storage.ErrUploadRange) {
			progress(w, rt.name, rt.ref, size) // tell the client where to continue
		}
		s.fail(w, r, err)
		return
	}
	progress(w, rt.name, rt.ref, size)
	w.WriteHeader(http.StatusAccepted)
}

func (s *Server) finishUpload(w http.ResponseWriter, r *http.Request, rt route) {
	d := digest.Digest(r.URL.Query().Get("digest"))
	if err := d.Validate(); err != nil {
		s.fail(w, r, fmt.Errorf("%w: the digest query parameter must hold a valid digest", storage.ErrDigestInvalid))
		return
	}
	if r.ContentLength != 0 { // the last chunk may ride on the PUT
		if size, err := s.appendChunk(r, rt.name, rt.ref); err != nil {
			if errors.Is(err, storage.ErrUploadRange) {
				progress(w, rt.name, rt.ref, size)
			}
			s.fail(w, r, err)
			return
		}
	}
	if err := s.store.FinishUpload(rt.name, rt.ref, d); err != nil {
		s.fail(w, r, err)
		return
	}
	created(w, rt.name, d)
}

// appendChunk adds the request body to an upload. With a Content-Range header the chunk must
// start where the upload ends, and the body must be as long as the range says.
func (s *Server) appendChunk(r *http.Request, name, id string) (int64, error) {
	header := r.Header.Get("Content-Range")
	if header == "" {
		return s.store.AppendUpload(name, id, -1, r.Body)
	}
	m := contentRangeRE.FindStringSubmatch(header)
	if m == nil {
		return 0, fmt.Errorf("%w: Content-Range must look like 0-1023", errBadUpload)
	}
	start, err1 := strconv.ParseInt(m[1], 10, 64)
	end, err2 := strconv.ParseInt(m[2], 10, 64)
	if err1 != nil || err2 != nil || start > end {
		return 0, fmt.Errorf("%w: Content-Range %q is not a valid range", errBadUpload, header)
	}
	want := end - start + 1
	if r.ContentLength >= 0 && r.ContentLength != want {
		return 0, fmt.Errorf("%w: Content-Range says %d bytes but the body has %d", errBadUpload, want, r.ContentLength)
	}
	// One byte more than the range, so a longer body is noticed.
	body := &countingReader{r: io.LimitReader(r.Body, want+1)}
	size, err := s.store.AppendUpload(name, id, start, body)
	if err == nil && body.n != want {
		return size, fmt.Errorf("%w: Content-Range says %d bytes but the body has %d", errBadUpload, want, body.n)
	}
	return size, err
}

type countingReader struct {
	r io.Reader
	n int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += int64(n)
	return n, err
}
