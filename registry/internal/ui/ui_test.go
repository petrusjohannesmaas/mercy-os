package ui

import (
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/petrusjohannesmaas/mercy-os/registry/internal/storage"
)

func wantStatus(t *testing.T, rec *httptest.ResponseRecorder, status int) string {
	t.Helper()
	if rec.Code != status {
		t.Fatalf("status %d, want %d, body:\n%s", rec.Code, status, rec.Body)
	}
	return rec.Body.String()
}

func wantContains(t *testing.T, body string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(body, p) && !strings.Contains(body, strings.ReplaceAll(html.EscapeString(p), "+", "&#43;")) {
			t.Errorf("page is missing %q:\n%s", p, body)
		}
	}
}

func wantAbsent(t *testing.T, body string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if strings.Contains(body, p) {
			t.Errorf("page must not contain %q:\n%s", p, body)
		}
	}
}

func TestSecurityHeadersOnEveryAnswer(t *testing.T) {
	e := newEnv(t)
	e.push("mercy/base", artifact{tags: []string{"1"}, files: []file{{"a.iso", []byte("x")}}})
	for _, target := range []string{"/ui/", "/ui/style.css", "/ui/logo.svg", "/ui/r/mercy/base", "/ui/r/mercy/base:1", "/ui/nothing", "/ui/r/Bad%20Name"} {
		h := e.get(target).Header()
		if got := h.Get("Content-Security-Policy"); got != "default-src 'none'; style-src 'self'; img-src 'self'; font-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'" {
			t.Errorf("%s: CSP %q", target, got)
		}
		if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Referrer-Policy") != "no-referrer" {
			t.Errorf("%s: missing nosniff or referrer policy", target)
		}
	}
	// The page must not need anything the policy blocks.
	body := e.get("/ui/").Body.String()
	wantAbsent(t, body, "<script", "style=", "onclick")
}

func TestOnlyGetAndHead(t *testing.T) {
	e := newEnv(t)
	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch} {
		rec := e.do(m, "/ui/")
		wantStatus(t, rec, http.StatusMethodNotAllowed)
		if rec.Header().Get("Allow") != "GET, HEAD" {
			t.Errorf("%s: Allow %q", m, rec.Header().Get("Allow"))
		}
	}
}

func TestHeadHasHeadersAndNoBody(t *testing.T) {
	e := newEnv(t)
	for _, target := range []string{"/ui/", "/ui/style.css", "/ui/logo.svg", "/ui/missing"} {
		rec := e.do(http.MethodHead, target)
		if rec.Body.Len() != 0 {
			t.Errorf("%s: HEAD sent a body", target)
		}
		get := e.get(target)
		if rec.Code != get.Code {
			t.Errorf("%s: HEAD %d, GET %d", target, rec.Code, get.Code)
		}
	}
	if rec := e.do(http.MethodHead, "/ui/"); rec.Header().Get("Content-Length") == "" {
		t.Error("HEAD of a page has no Content-Length")
	}
}

func TestStylesheet(t *testing.T) {
	e := newEnv(t)
	rec := e.get("/ui/style.css")
	body := wantStatus(t, rec, http.StatusOK)
	wantContains(t, body, "#f4efe1", "#0040be", "focus-visible")
	if !strings.HasPrefix(rec.Header().Get("Content-Type"), "text/css") {
		t.Errorf("type %q", rec.Header().Get("Content-Type"))
	}
	again := e.do(http.MethodGet, "/ui/style.css", "If-None-Match", rec.Header().Get("ETag"))
	wantStatus(t, again, http.StatusNotModified)
	wantAbsent(t, body, "@import", "url(http")
}

func TestLogo(t *testing.T) {
	e := newEnv(t)
	wantContains(t, wantStatus(t, e.get("/ui/"), http.StatusOK),
		`<img src="/ui/mark.svg"`, `<link rel="icon" type="image/svg+xml" href="/ui/logo.svg">`)
	for _, target := range []string{"/ui/logo.svg", "/ui/mark.svg"} {
		rec := e.get(target)
		wantContains(t, wantStatus(t, rec, http.StatusOK), "<svg")
		if got := rec.Header().Get("Content-Type"); got != "image/svg+xml" {
			t.Errorf("%s: type %q", target, got)
		}
		again := e.do(http.MethodGet, target, "If-None-Match", rec.Header().Get("ETag"))
		wantStatus(t, again, http.StatusNotModified)
	}
}

func TestFontsInTheStylesheetAreServed(t *testing.T) {
	e := newEnv(t)
	urls := regexp.MustCompile(`url\("([^"]+)"\)`).FindAllStringSubmatch(e.get("/ui/style.css").Body.String(), -1)
	if len(urls) != 5 {
		t.Fatalf("the stylesheet names %d fonts, want 5", len(urls))
	}
	for _, u := range urls {
		rec := e.get(u[1])
		body := wantStatus(t, rec, http.StatusOK)
		if !strings.HasPrefix(body, "wOF2") || rec.Header().Get("Content-Type") != "font/woff2" {
			t.Errorf("%s is not served as a woff2 font", u[1])
		}
	}
}

func TestEmptyRepositoriesPageShowsAnExample(t *testing.T) {
	body := wantStatus(t, newEnv(t).get("/ui/"), http.StatusOK)
	wantContains(t, body, "holds nothing yet", "oras push --plain-http", "registry.lan:5000/mercy/base:0.1.0", "Disk space", "Free")
	wantAbsent(t, body, "<table")
}

func TestRepositoriesPage(t *testing.T) {
	e := newEnv(t)
	shared := []byte(strings.Repeat("s", 1500))
	e.push("mercy/base", artifact{tags: []string{"0.1.0"}, artifactType: "application/vnd.mercy.base.iso",
		files: []file{{"base.iso", shared}}})
	e.push("mercy/base", artifact{tags: []string{"0.1.1"}, artifactType: "application/vnd.mercy.base.iso",
		files: []file{{"base.iso", shared}}})
	e.push("mercy", artifact{tags: []string{"latest"}, files: []file{{"notes.txt", []byte("hello")}}})
	e.setPushTime("mercy/base", "0.1.0", time.Date(2026, 12, 1, 8, 5, 0, 0, time.UTC))
	e.setPushTime("mercy/base", "0.1.1", time.Date(2026, 12, 15, 22, 40, 0, 0, time.UTC))
	e.setPushTime("mercy", "latest", time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC))

	body := wantStatus(t, e.get("/ui/"), http.StatusOK)
	wantContains(t, body,
		`<a href="/ui/r/mercy/base">mercy/base</a>`, `<a href="/ui/r/mercy">mercy</a>`,
		`<time datetime="2026-12-15T22:40:00Z">15 December 2026, 22:40</time>`,
		"Used", "Free", "<h1>Repositories</h1>")
	wantAbsent(t, body, "<caption>", "Size covers", "<footer>")
	if strings.Index(body, ">mercy/base<") > strings.Index(body, ">mercy<") {
		t.Error("the repository pushed last should come first")
	}
	// The shared 1500 byte layer counts once: 1.5 kB layer + 2 manifests + 2 identical configs' one blob.
	row := body[strings.Index(body, ">mercy/base<"):]
	row = row[:strings.Index(row, "</tr>")]
	wantContains(t, row, `<td class="num">2</td>`, "kB")
	if strings.Contains(row, "3 kB") {
		t.Errorf("shared layer was counted twice: %s", row)
	}
}

func TestRepositoryPageListsTagsNewestFirst(t *testing.T) {
	e := newEnv(t)
	e.push("mercy/base", artifact{tags: []string{"old"}, artifactType: "application/vnd.mercy.base.iso", files: []file{{"a", []byte("aaaa")}}})
	newest := e.push("mercy/base", artifact{tags: []string{"new"}, emptyConfig: true, files: []file{{"b", []byte("bbbbbbbb")}}})
	e.push("mercy/base", artifact{tags: []string{"plain"}, files: []file{{"c", []byte("c")}}})
	e.setPushTime("mercy/base", "old", time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC))
	e.setPushTime("mercy/base", "new", time.Date(2026, 12, 15, 22, 40, 0, 0, time.UTC))
	e.setPushTime("mercy/base", "plain", time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC))

	body := wantStatus(t, e.get("/ui/r/mercy/base"), http.StatusOK)
	wantContains(t, body, `<a href="/ui/r/mercy/base:new">new</a>`, shortDigest(newest.Digest),
		"application/vnd.mercy.base.iso", "application/vnd.mercy.config.v1+json",
		"2 January 2026, 03:04")
	wantAbsent(t, body, "<caption>", "not listed", "<footer>")
	i, j, k := strings.Index(body, ">new<"), strings.Index(body, ">plain<"), strings.Index(body, ">old<")
	if !(i < j && j < k) {
		t.Errorf("tags are not newest first: %d %d %d", i, j, k)
	}
	if strings.Contains(body, "vnd.oci.empty") {
		t.Error("the OCI empty type is noise")
	}
}

func TestSlashInNameIsNotConfusedWithATag(t *testing.T) {
	e := newEnv(t)
	e.push("mercy", artifact{tags: []string{"base"}, files: []file{{"outer", []byte("1")}}})
	e.push("mercy/base", artifact{tags: []string{"1.0"}, files: []file{{"inner", []byte("2")}}})

	wantContains(t, wantStatus(t, e.get("/ui/r/mercy/base"), 200), "<h1>mercy/base</h1>", "1.0")
	wantContains(t, wantStatus(t, e.get("/ui/r/mercy:base"), 200), "outer")
	wantContains(t, wantStatus(t, e.get("/ui/r/mercy/base:1.0"), 200), "inner")
	wantStatus(t, e.get("/ui/r/mercy:1.0"), http.StatusNotFound)
}

func TestArtifactPage(t *testing.T) {
	e := newEnv(t)
	m := e.push("mercy/base", artifact{
		tags: []string{"0.1.0"}, artifactType: "application/vnd.mercy.base.iso",
		annotations: map[string]string{"org.opencontainers.image.created": "2026-12-15T22:40:00Z"},
		files:       []file{{"mercy.iso", []byte(strings.Repeat("i", 2_500_000))}, {"mercy.iso.sha256", []byte("abc")}},
	})
	body := wantStatus(t, e.get("/ui/r/mercy/base:0.1.0"), http.StatusOK)
	wantContains(t, body,
		string(m.Digest), "application/vnd.oci.image.manifest.v1+json", "application/vnd.mercy.base.iso",
		"org.opencontainers.image.created", "2026-12-15T22:40:00Z",
		"mercy.iso", "2.5 MB", "mercy.iso.sha256", "application/octet-stream",
		"/ui/download/mercy/base@"+string(m.Digest)+"/"+string(m.Content.Layers[0].Digest),
		"oras pull --plain-http registry.lan:5000/mercy/base:0.1.0",
		"application/vnd.mercy.config.v1+json", // a real config is listed as a file
	)
	byDigest := wantStatus(t, e.get("/ui/r/mercy/base@"+string(m.Digest)), http.StatusOK)
	wantContains(t, byDigest, "oras pull --plain-http registry.lan:5000/mercy/base@"+string(m.Digest))
}

func TestEmptyConfigIsNotAFileAndNotAType(t *testing.T) {
	e := newEnv(t)
	m := e.push("docs", artifact{tags: []string{"1"}, emptyConfig: true, files: []file{{"guide.pdf", []byte("pdf")}}})
	body := wantStatus(t, e.get("/ui/r/docs:1"), http.StatusOK)
	wantAbsent(t, body, "vnd.oci.empty.v1+json", "/ui/download/docs@"+string(m.Digest)+"/"+string(digest.FromBytes([]byte("{}"))))
	wantContains(t, body, "guide.pdf", "none")
}

func TestPullCommandOverTLSHasNoPlainHTTP(t *testing.T) {
	e := newEnv(t)
	e.push("a", artifact{tags: []string{"1"}})
	req := httptest.NewRequest(http.MethodGet, "https://registry.example/ui/r/a:1", nil)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	body := wantStatus(t, rec, 200)
	wantContains(t, body, "oras pull registry.example/a:1")
	wantAbsent(t, body, "--plain-http")
}

func TestHostileHostHeaderCannotInjectIntoTheCommand(t *testing.T) {
	e := newEnv(t)
	e.push("a", artifact{tags: []string{"1"}})
	for _, host := range []string{"x; rm -rf ~", "a$(id)", "a b", "x'y"} {
		req := httptest.NewRequest(http.MethodGet, "/ui/r/a:1", nil)
		req.Host = host
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		body := rec.Body.String()
		wantAbsent(t, body, "rm -rf", "$(id)", "x'y")
		wantContains(t, body, "oras pull --plain-http REGISTRY/a:1")
	}
}

func TestIndexListsChildrenAsLinks(t *testing.T) {
	e := newEnv(t)
	a := e.push("multi", artifact{files: []file{{"a", []byte("a")}}})
	b := e.push("multi", artifact{files: []file{{"b", []byte("b")}}})
	idx := e.pushIndex("multi", []string{"v1"}, a, b)
	body := wantStatus(t, e.get("/ui/r/multi:v1"), http.StatusOK)
	wantContains(t, body, "image index", `href="/ui/r/multi@`+string(a.Digest)+`"`, `href="/ui/r/multi@`+string(b.Digest)+`"`)
	_ = idx
	wantContains(t, wantStatus(t, e.get("/ui/r/multi"), 200), "image index")
}

func TestReferrersAreListedAndSubjectLinked(t *testing.T) {
	e := newEnv(t)
	base := e.push("signed", artifact{tags: []string{"1"}, files: []file{{"f", []byte("f")}}})
	sig := e.push("signed", artifact{artifactType: "application/vnd.example.signature", emptyConfig: true,
		subject: &v1.Descriptor{MediaType: base.MediaType, Digest: base.Digest, Size: int64(len(base.Body))}})

	body := wantStatus(t, e.get("/ui/r/signed:1"), http.StatusOK)
	wantContains(t, body, "Attached artifacts", "application/vnd.example.signature", `href="/ui/r/signed@`+string(sig.Digest)+`"`)

	sigPage := wantStatus(t, e.get("/ui/r/signed@"+string(sig.Digest)), http.StatusOK)
	wantContains(t, sigPage, "Attached to", `href="/ui/r/signed@`+string(base.Digest)+`"`)
	wantAbsent(t, wantStatus(t, e.get("/ui/r/signed@"+string(base.Digest)), 200)+"", "Attached to")
}

func TestHostileTextIsEscaped(t *testing.T) {
	e := newEnv(t)
	evil := []string{`<script>alert(1)</script>`, "../../etc/passwd", `"><img src=x onerror=alert(1)>`, "line1\nline2", `a'b"c`}
	ann := map[string]string{}
	var files []file
	for i, s := range evil {
		ann["k"+string(rune('a'+i))+"."+s] = s
		files = append(files, file{s, []byte{byte(i)}})
	}
	m := e.push("evil", artifact{tags: []string{"t"}, annotations: ann, files: files, artifactType: "application/x;<script>"})
	for _, target := range []string{"/ui/r/evil:t", "/ui/r/evil"} {
		body := wantStatus(t, e.get(target), 200)
		wantAbsent(t, body, "<script>", "<img src=x", `"><img src=x`)
		wantContains(t, body, "&lt;script&gt;")
	}
	_ = m
}

func TestNotFoundPagesAreStyledAndBadNamesToo(t *testing.T) {
	e := newEnv(t)
	e.push("real", artifact{tags: []string{"1"}})
	for _, target := range []string{
		"/ui/nothing", "/ui/r/", "/ui/r/missing", "/ui/r/real:nope", "/ui/r/real@sha256:" + strings.Repeat("0", 64),
		"/ui/r/Bad%20Name", "/ui/r/../x", "/ui/r/real@notadigest", "/ui/r/real:bad%20tag", "/ui/r/_blobs", "/ui/r/real/",
		"/ui/download/", "/ui/download/real", "/ui/download/real@x/y",
	} {
		body := wantStatus(t, e.get(target), http.StatusNotFound)
		wantContains(t, body, "Page not found", "/ui/style.css")
	}
}

func TestDownload(t *testing.T) {
	e := newEnv(t)
	data := []byte("0123456789abcdefghij")
	m := e.push("mercy/base", artifact{tags: []string{"1"}, files: []file{{"my image.iso", data}}})
	file := m.Content.Layers[0]
	url := "/ui/download/mercy/base@" + string(m.Digest) + "/" + string(file.Digest)

	rec := e.get(url)
	if wantStatus(t, rec, 200) != string(data) {
		t.Error("wrong bytes")
	}
	h := rec.Header()
	if h.Get("Content-Type") != "application/octet-stream" || h.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("headers %v", h)
	}
	if got := h.Get("Content-Disposition"); got != `attachment; filename="my image.iso"` {
		t.Errorf("disposition %q", got)
	}

	// Range works.
	part := e.do(http.MethodGet, url, "Range", "bytes=5-9")
	if body := wantStatus(t, part, http.StatusPartialContent); body != "56789" {
		t.Errorf("range gave %q", body)
	}
	if part.Header().Get("Content-Range") != "bytes 5-9/20" {
		t.Errorf("Content-Range %q", part.Header().Get("Content-Range"))
	}
	wantStatus(t, e.do(http.MethodGet, url, "Range", "bytes=50-60"), http.StatusRequestedRangeNotSatisfiable)

	// HEAD sends the length and no body.
	head := e.do(http.MethodHead, url)
	if head.Body.Len() != 0 || head.Header().Get("Content-Length") != "20" {
		t.Errorf("HEAD: %d body bytes, length %q", head.Body.Len(), head.Header().Get("Content-Length"))
	}
	wantStatus(t, e.do(http.MethodPost, url), http.StatusMethodNotAllowed)
}

func TestDownloadRefusesFilesTheManifestDoesNotList(t *testing.T) {
	e := newEnv(t)
	a := e.push("one", artifact{tags: []string{"1"}, files: []file{{"a", []byte("aaa")}}})
	b := e.push("one", artifact{tags: []string{"2"}, files: []file{{"b", []byte("bbb")}}})
	empty := e.push("one", artifact{tags: []string{"3"}, emptyConfig: true, files: []file{{"c", []byte("ccc")}}})
	other := e.push("two", artifact{tags: []string{"1"}, files: []file{{"secret", []byte("secret")}}})

	notListed := []string{
		"/ui/download/one@" + string(a.Digest) + "/" + string(b.Content.Layers[0].Digest),          // layer of another manifest
		"/ui/download/one@" + string(a.Digest) + "/" + string(digest.FromBytes([]byte("nothing"))), // unknown blob
		"/ui/download/one@" + string(a.Digest) + "/" + string(a.Digest),                            // the manifest itself
		"/ui/download/one@" + string(empty.Digest) + "/" + string(empty.Content.Config.Digest),     // the empty config
		"/ui/download/one@" + string(a.Digest) + "/" + string(other.Content.Layers[0].Digest),      // another repository's blob
		"/ui/download/two@" + string(other.Digest) + "/" + string(other.Content.Layers[0].Digest) + "x",
		"/ui/download/one@" + string(other.Digest) + "/" + string(other.Content.Layers[0].Digest), // manifest of another repository
	}
	for _, u := range notListed {
		wantStatus(t, e.get(u), http.StatusNotFound)
	}
	wantStatus(t, e.get("/ui/download/one@"+string(a.Digest)+"/"+string(a.Content.Layers[0].Digest)), 200)
	// The real config is a listed file and may be downloaded.
	wantStatus(t, e.get("/ui/download/one@"+string(a.Digest)+"/"+string(a.Content.Config.Digest)), 200)
}

func TestDownloadNameFromHostileTitles(t *testing.T) {
	e := newEnv(t)
	cases := map[string]string{
		"../../etc/passwd":       `attachment; filename=passwd`,
		`..\..\windows\evil.exe`: `attachment; filename=evil.exe`,
		"a\r\nSet-Cookie: x=1":   "", // checked below: no header injection
		`quo"te.txt`:             `attachment; filename="quo\"te.txt"`,
		"":                       "",
		"..":                     "",
		"ünï.iso":                "",
	}
	for title, want := range cases {
		m := e.push("n", artifact{files: []file{{title, []byte("x" + title)}}})
		rec := e.get("/ui/download/n@" + string(m.Digest) + "/" + string(m.Content.Layers[0].Digest))
		wantStatus(t, rec, 200)
		got := rec.Header().Get("Content-Disposition")
		if want != "" && got != want {
			t.Errorf("title %q: disposition %q, want %q", title, got, want)
		}
		if strings.ContainsAny(got, "\r\n") || rec.Header().Get("Set-Cookie") != "" {
			t.Errorf("title %q injected a header: %q", title, got)
		}
		if strings.Contains(got, "/") || strings.Contains(got, `\`) && !strings.Contains(got, `\"`) {
			t.Errorf("title %q kept a path: %q", title, got)
		}
		if title == "" || title == ".." {
			wantContains(t, got, "filename="+strings.TrimPrefix(shortDigest(m.Content.Layers[0].Digest), "sha256:"))
		}
	}
}

func TestDownloadNameUnit(t *testing.T) {
	d := digest.FromString("x")
	short := strings.TrimPrefix(shortDigest(d), "sha256:")
	for in, want := range map[string]string{
		"file.iso": "file.iso", "dir/file.iso": "file.iso", "/abs/x": "x", "a/b/": "b", "": short, ".": short, "..": short,
		"/": short, "tab\there": "tabhere", "  spaced.txt ": "spaced.txt", "bad\xffutf.txt": "badutf.txt",
	} {
		if got := downloadName(in, d); got != want {
			t.Errorf("downloadName(%q) = %q, want %q", in, got, want)
		}
	}
	if got := downloadName(strings.Repeat("é", 300), d); len(got) > maxFileName || !strings.HasPrefix(got, "é") {
		t.Errorf("long name not shortened properly: %d bytes", len(got))
	}
}

func TestHumanSize(t *testing.T) {
	for n, want := range map[int64]string{
		0: "0 B", 999: "999 B", 1000: "1 kB", 1500: "1.5 kB", 2_500_000: "2.5 MB", 1_500_000_000: "1.5 GB", 3_000_000_000_000: "3 TB",
	} {
		if got := humanSize(n); got != want {
			t.Errorf("humanSize(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestSafeHost(t *testing.T) {
	for in, want := range map[string]string{
		"registry.lan:5000": "registry.lan:5000", "localhost": "localhost", "192.168.1.5:5000": "192.168.1.5:5000",
		"[::1]:5000": "[::1]:5000", "": "REGISTRY", "a b": "REGISTRY", "a;b": "REGISTRY", "a:b": "REGISTRY",
	} {
		if got := safeHost(in); got != want {
			t.Errorf("safeHost(%q) = %q, want %q", in, got, want)
		}
	}
}

// A damaged manifest must not take the other versions down with it.
func TestDamagedManifestOnlyHidesItself(t *testing.T) {
	var logs strings.Builder
	e := newEnv(t)
	e.h = New(e.store, slog.New(slog.NewTextHandler(&logs, nil)))
	good := e.push("mix", artifact{tags: []string{"good"}, files: []file{{"g", []byte("g")}}})
	bad := e.push("mix", artifact{tags: []string{"bad"}, files: []file{{"b", []byte("bbb")}}})
	e.push("other", artifact{tags: []string{"1"}})
	path := filepath.Join(e.root, "blobs", "sha256", bad.Digest.Encoded()[:2], bad.Digest.Encoded())
	if err := os.WriteFile(path, []byte("not json"), 0o644); err != nil {
		t.Fatal(err)
	}

	body := wantStatus(t, e.get("/ui/r/mix"), http.StatusOK)
	wantContains(t, body, ">good<", ">bad<", "Unreadable")
	wantContains(t, wantStatus(t, e.get("/ui/"), http.StatusOK), ">mix<", ">other<")
	wantStatus(t, e.get("/ui/r/mix:good"), http.StatusOK)
	_ = good

	rec := e.get("/ui/r/mix:bad")
	got := wantStatus(t, rec, http.StatusInternalServerError)
	wantAbsent(t, got, e.root, "blobs", "json", "<html")
	wantContains(t, logs.String(), "web page failed")
}

type brokenStore struct{ storage.Store }

func (brokenStore) Repositories() ([]string, error) { return nil, os.ErrPermission }

func TestInternalErrorIsPlainAndDoesNotLeak(t *testing.T) {
	var logs strings.Builder
	rec := httptest.NewRecorder()
	New(brokenStore{}, slog.New(slog.NewTextHandler(&logs, nil))).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ui/", nil))
	body := wantStatus(t, rec, http.StatusInternalServerError)
	wantAbsent(t, body, "permission", "<html")
	wantContains(t, logs.String(), "permission denied", "level=ERROR")
	if rec.Header().Get("Content-Security-Policy") == "" {
		t.Error("the error page has no security headers")
	}
}

func TestTemplateErrorSendsNothingHalfDone(t *testing.T) {
	s := New(nil, slog.New(slog.DiscardHandler)).(*server)
	s.pages["notfound"] = brokenTemplate(t)
	rec := httptest.NewRecorder()
	s.render(rec, httptest.NewRequest(http.MethodGet, "/ui/x", nil), 200, "notfound", page{})
	wantStatus(t, rec, http.StatusInternalServerError)
	if strings.Contains(rec.Body.String(), "before") {
		t.Error("part of the page was sent")
	}
}

var _ = io.Discard
