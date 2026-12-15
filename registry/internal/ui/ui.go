// Package ui serves the read-only web pages.
package ui

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"html/template"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/petrusjohannesmaas/mercy-os/registry/internal/storage"
)

//go:embed templates/*.html static/style.css
var assets embed.FS

// The strict policy is safe because the pages use no scripts, images, fonts or inline styles.
const contentSecurityPolicy = "default-src 'none'; style-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

var errNotFound = errors.New("not found")

type server struct {
	store   storage.Store
	pages   map[string]*template.Template
	css     []byte
	cssETag string
}

// New returns the handler for everything under /ui/.
func New(store storage.Store) http.Handler {
	funcs := template.FuncMap{"size": sizeHTML, "when": whenHTML}
	pages := map[string]*template.Template{}
	for _, name := range []string{"repos", "repo", "artifact", "notfound"} {
		pages[name] = template.Must(template.New(name).Funcs(funcs).ParseFS(assets, "templates/base.html", "templates/"+name+".html"))
	}
	css, err := assets.ReadFile("static/style.css")
	if err != nil {
		panic(err) // the file is embedded, so this is a build mistake
	}
	sum := sha256.Sum256(css)
	return &server{store: store, pages: pages, css: css, cssETag: `"` + hex.EncodeToString(sum[:8]) + `"`}
}

func (s *server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", contentSecurityPolicy)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")

	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		h.Set("Allow", "GET, HEAD")
		http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		return
	}

	p := r.URL.Path
	var err error
	switch {
	case p == "/ui":
		http.Redirect(w, r, "/ui/", http.StatusMovedPermanently)
		return
	case p == "/ui/":
		err = s.repositories(w, r)
	case p == "/ui/style.css":
		h.Set("Content-Type", "text/css; charset=utf-8")
		h.Set("Cache-Control", "no-cache")
		h.Set("ETag", s.cssETag)
		http.ServeContent(w, r, "style.css", time.Time{}, bytes.NewReader(s.css))
	case strings.HasPrefix(p, "/ui/r/"):
		err = s.repositoryOrArtifact(w, r, strings.TrimPrefix(p, "/ui/r/"))
	case strings.HasPrefix(p, "/ui/download/"):
		err = s.download(w, r, strings.TrimPrefix(p, "/ui/download/"))
	default:
		err = errNotFound
	}
	if err != nil {
		s.fail(w, r, err)
	}
}

// fail answers with the styled 404 page when the thing asked for does not exist, and with a
// plain 500 page otherwise. The 500 page says nothing about the cause, because errors from
// the store can hold file paths. The log has the details.
func (s *server) fail(w http.ResponseWriter, r *http.Request, err error) {
	for _, notFound := range []error{
		errNotFound, storage.ErrNameInvalid, storage.ErrTagInvalid, storage.ErrDigestInvalid,
		storage.ErrNameUnknown, storage.ErrManifestUnknown, storage.ErrBlobUnknown,
	} {
		if errors.Is(err, notFound) {
			s.render(w, r, http.StatusNotFound, "notfound", page{Title: "Page not found"})
			return
		}
	}
	slog.Error("web page failed", "path", r.URL.Path, "error", err)
	plainError(w, r)
}

func plainError(w http.ResponseWriter, r *http.Request) {
	http.Error(w, "Internal server error", http.StatusInternalServerError)
}

// render builds the whole page in memory first, so a template error never sends half a page.
func (s *server) render(w http.ResponseWriter, r *http.Request, status int, name string, data any) {
	var buf bytes.Buffer
	if err := s.pages[name].ExecuteTemplate(&buf, "base", data); err != nil {
		slog.Error("web template failed", "page", name, "error", err)
		plainError(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Content-Length", strconv.Itoa(buf.Len()))
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		w.Write(buf.Bytes())
	}
}
