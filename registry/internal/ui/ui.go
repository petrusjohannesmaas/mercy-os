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

//go:embed templates/*.html static/style.css static/logo.svg static/mark.svg static/fonts/*.woff2
var assets embed.FS

// The strict policy is safe because the pages use no scripts or inline styles, and load the
// logo and the fonts from here.
const contentSecurityPolicy = "default-src 'none'; style-src 'self'; img-src 'self'; font-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'"

var errNotFound = errors.New("not found")

type server struct {
	store storage.Store
	log   *slog.Logger
	pages map[string]*template.Template
	// static holds the stylesheet, the logo and the fonts, by the path they are served at.
	// logo.svg is the blue tile for the browser tab, and mark.svg the plain mark for the header.
	static map[string]staticFile
}

// staticFile is an embedded file with the headers it is served with.
type staticFile struct {
	data        []byte
	contentType string
	cache       string
	etag        string
}

func loadStatic(name, contentType, cache string) staticFile {
	data, err := assets.ReadFile("static/" + name)
	if err != nil {
		panic(err) // the file is embedded, so this is a build mistake
	}
	sum := sha256.Sum256(data)
	return staticFile{data: data, contentType: contentType, cache: cache, etag: `"` + hex.EncodeToString(sum[:8]) + `"`}
}

func (f staticFile) serve(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", f.contentType)
	h.Set("Cache-Control", f.cache)
	h.Set("ETag", f.etag)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(f.data))
}

// New returns the handler for everything under /ui/.
func New(store storage.Store, log *slog.Logger) http.Handler {
	funcs := template.FuncMap{"size": sizeHTML, "when": whenHTML}
	pages := map[string]*template.Template{}
	for _, name := range []string{"repos", "repo", "artifact", "notfound"} {
		pages[name] = template.Must(template.New(name).Funcs(funcs).ParseFS(assets, "templates/base.html", "templates/"+name+".html"))
	}
	static := map[string]staticFile{
		"/ui/style.css": loadStatic("style.css", "text/css; charset=utf-8", "no-cache"),
		"/ui/logo.svg":  loadStatic("logo.svg", "image/svg+xml", "no-cache"),
		"/ui/mark.svg":  loadStatic("mark.svg", "image/svg+xml", "no-cache"),
	}
	for _, name := range []string{"ibm-plex-sans-400", "ibm-plex-sans-600", "ibm-plex-sans-700", "ibm-plex-mono-400", "ibm-plex-mono-600"} {
		file := "fonts/" + name + ".woff2"
		static["/ui/"+file] = loadStatic(file, "font/woff2", "max-age=86400")
	}
	return &server{store: store, log: log, pages: pages, static: static}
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
	if f, ok := s.static[p]; ok {
		f.serve(w, r)
		return
	}
	var err error
	switch {
	case p == "/ui/":
		err = s.repositories(w, r)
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
	s.log.Error("web page failed", "path", r.URL.Path, "error", err)
	plainError(w)
}

func plainError(w http.ResponseWriter) {
	http.Error(w, "Internal server error", http.StatusInternalServerError)
}

// render builds the whole page in memory first, so a template error never sends half a page.
func (s *server) render(w http.ResponseWriter, r *http.Request, status int, name string, data any) {
	var buf bytes.Buffer
	if err := s.pages[name].ExecuteTemplate(&buf, "base", data); err != nil {
		s.log.Error("web template failed", "page", name, "error", err)
		plainError(w)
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
