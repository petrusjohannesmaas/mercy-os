package ui

import (
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/opencontainers/go-digest"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/petrusjohannesmaas/mercy-os/registry/internal/storage"
)

const maxIndexDepth = 4

// page is the part every view shares.
type page struct{ Title string }

type repoRow struct {
	Name, URL string
	Tags      int
	Size      int64
	Last      time.Time
	Broken    bool
}

type reposView struct {
	page
	Repos     []repoRow
	HaveUsage bool
	Used      int64
	Free      int64
	LoginCmd  string
	PushCmd   string
}

type tagRow struct {
	Name, URL string
	Digest    digest.Digest
	Short     string
	Type      string
	Size      int64
	Pushed    time.Time
	Broken    bool
}

type repoView struct {
	page
	Name string
	Tags []tagRow
}

type keyValue struct{ Key, Value string }

type fileRow struct {
	Name, MediaType, URL string
	Size                 int64
}

type linkRow struct {
	Digest                         digest.Digest
	Short                          string
	URL, MediaType, Type, Platform string
	Size                           int64
}

type artifactView struct {
	page
	Repo, RepoURL    string
	RefSep, RefShown string
	Digest           digest.Digest
	MediaType, Type  string
	Size             int64
	Subject          *linkRow
	PullCmd          string
	Files            []fileRow
	Children         []linkRow
	Annotations      []keyValue
	Referrers        []linkRow
}

func repoURL(name string) string { return "/ui/r/" + name }

func (s *server) repositories(w http.ResponseWriter, r *http.Request) error {
	names, err := s.store.Repositories()
	if err != nil {
		return err
	}
	view := reposView{page: page{Title: "Repositories"}}
	for _, name := range names {
		view.Repos = append(view.Repos, s.repoSummary(name))
	}
	// Newest first. A repository with no tags goes last.
	sort.SliceStable(view.Repos, func(i, j int) bool { return view.Repos[i].Last.After(view.Repos[j].Last) })

	if u, err := s.store.Usage(); err != nil {
		s.log.Warn("web page could not read disk usage", "error", err)
	} else {
		view.HaveUsage, view.Used, view.Free = true, u.Used, u.Free
	}
	host, plain := safeHost(r.Host), r.TLS == nil
	view.LoginCmd = orasCommand("oras login", plain, host)
	view.PushCmd = orasCommand("oras push", plain, "--artifact-type application/vnd.mercy.base.iso "+host+"/mercy/base:0.1.0 mercy-base.iso")
	s.render(w, r, http.StatusOK, "repos", view)
	return nil
}

// orasCommand adds --plain-http after the oras sub-command when the page came over plain HTTP.
func orasCommand(command string, plainHTTP bool, rest string) string {
	if plainHTTP {
		command += " --plain-http"
	}
	return command + " " + rest
}

// repoSummary counts a repository's tags and its distinct bytes. A repository whose tags
// cannot be listed still gets a row, marked as broken.
func (s *server) repoSummary(name string) repoRow {
	row := repoRow{Name: name, URL: repoURL(name)}
	tags, err := s.store.Tags(name)
	if err != nil {
		s.log.Error("web page could not list tags", "repository", name, "error", err)
		row.Broken = true
		return row
	}
	row.Tags = len(tags)
	seen := map[digest.Digest]int64{}
	for _, t := range tags {
		if t.Updated.After(row.Last) {
			row.Last = t.Updated
		}
		if m, err := s.store.Manifest(name, t.Digest.String()); err != nil {
			s.log.Error("web page could not read a manifest", "repository", name, "digest", t.Digest, "error", err)
		} else {
			s.addBlobs(name, m, seen, 0)
		}
	}
	for _, n := range seen {
		row.Size += n
	}
	return row
}

// addBlobs records the manifest, its config and its layers by digest, so a blob shared by
// several manifests is counted once. For an index it follows the children it can read.
func (s *server) addBlobs(repo string, m storage.Manifest, seen map[digest.Digest]int64, depth int) {
	seen[m.Digest] = int64(len(m.Body))
	if m.Content.Config != nil {
		seen[m.Content.Config.Digest] = m.Content.Config.Size
	}
	for _, l := range m.Content.Layers {
		seen[l.Digest] = l.Size
	}
	if depth >= maxIndexDepth {
		return
	}
	for _, c := range m.Content.Manifests {
		if _, done := seen[c.Digest]; done {
			continue
		}
		seen[c.Digest] = c.Size
		if child, err := s.store.Manifest(repo, c.Digest.String()); err == nil {
			s.addBlobs(repo, child, seen, depth+1)
		}
	}
}

// manifestSize is the total of the distinct blobs one manifest needs.
func (s *server) manifestSize(repo string, m storage.Manifest) int64 {
	seen := map[digest.Digest]int64{}
	s.addBlobs(repo, m, seen, 0)
	var total int64
	for _, n := range seen {
		total += n
	}
	return total
}

// realConfig is the manifest's config, or nil when it has none or only the empty placeholder
// that oras adds.
func realConfig(c storage.Content) *v1.Descriptor {
	if c.Config == nil || c.Config.Digest == v1.DescriptorEmptyJSON.Digest || c.Config.MediaType == v1.MediaTypeEmptyJSON {
		return nil
	}
	return c.Config
}

// artifactType is the manifest's own type, or the config media type for older style
// artifacts. The OCI empty type is noise, so it counts as no type.
func artifactType(c storage.Content) string {
	if c.ArtifactType != "" {
		return c.ArtifactType
	}
	if config := realConfig(c); config != nil {
		return config.MediaType
	}
	if len(c.Manifests) > 0 || c.MediaType == v1.MediaTypeImageIndex {
		return "image index"
	}
	return ""
}

func (s *server) repositoryOrArtifact(w http.ResponseWriter, r *http.Request, rest string) error {
	if name, ref, ok := strings.Cut(rest, "@"); ok {
		return s.artifact(w, r, name, ref, "@")
	}
	// A tag cannot hold a slash, so a colon after the last slash starts the tag.
	if i := strings.LastIndex(rest, ":"); i > strings.LastIndex(rest, "/") {
		return s.artifact(w, r, rest[:i], rest[i+1:], ":")
	}
	return s.repository(w, r, rest)
}

func (s *server) repository(w http.ResponseWriter, r *http.Request, name string) error {
	tags, err := s.store.Tags(name)
	if err != nil {
		return err
	}
	view := repoView{page: page{Title: name}, Name: name}
	for _, t := range tags {
		row := tagRow{Name: t.Name, URL: repoURL(name + ":" + t.Name), Digest: t.Digest, Short: shortDigest(t.Digest), Pushed: t.Updated}
		if m, err := s.store.Manifest(name, t.Digest.String()); err != nil {
			s.log.Error("web page could not read a manifest", "repository", name, "tag", t.Name, "error", err)
			row.Broken = true
		} else {
			row.Type = artifactType(m.Content)
			row.Size = s.manifestSize(name, m)
		}
		view.Tags = append(view.Tags, row)
	}
	sort.SliceStable(view.Tags, func(i, j int) bool { return view.Tags[i].Pushed.After(view.Tags[j].Pushed) })
	s.render(w, r, http.StatusOK, "repo", view)
	return nil
}

func (s *server) artifact(w http.ResponseWriter, r *http.Request, repo, ref, sep string) error {
	m, err := s.store.Manifest(repo, ref)
	if err != nil {
		return err
	}
	shown := ref
	if sep == "@" {
		shown = shortDigest(m.Digest)
	}
	view := artifactView{
		page: page{Title: repo + sep + shown}, Repo: repo, RepoURL: repoURL(repo), RefSep: sep, RefShown: shown,
		Digest: m.Digest, MediaType: m.MediaType, Type: artifactType(m.Content), Size: int64(len(m.Body)),
	}
	view.PullCmd = orasCommand("oras pull", r.TLS == nil, safeHost(r.Host)+"/"+repo+sep+ref)

	c := m.Content
	if config := realConfig(c); config != nil {
		view.Files = append(view.Files, s.fileRow(repo, m.Digest, *config, "(config)"))
	}
	for _, l := range c.Layers {
		view.Files = append(view.Files, s.fileRow(repo, m.Digest, l, "(no name)"))
	}
	for _, child := range c.Manifests {
		view.Children = append(view.Children, s.linkRow(repo, child))
	}
	if c.Subject != nil {
		l := s.linkRow(repo, *c.Subject)
		view.Subject = &l
	}
	for k, v := range c.Annotations {
		view.Annotations = append(view.Annotations, keyValue{k, v})
	}
	sort.Slice(view.Annotations, func(i, j int) bool { return view.Annotations[i].Key < view.Annotations[j].Key })

	// Referrers reads every manifest of the repository, so one damaged manifest makes it fail.
	// The rest of the page is still true, so show it without the list.
	refs, err := s.store.Referrers(repo, m.Digest)
	if err != nil {
		s.log.Error("web page could not list referrers", "repository", repo, "digest", m.Digest, "error", err)
	}
	for _, d := range refs {
		view.Referrers = append(view.Referrers, s.linkRow(repo, d))
	}
	s.render(w, r, http.StatusOK, "artifact", view)
	return nil
}

func (s *server) fileRow(repo string, manifest digest.Digest, d v1.Descriptor, fallback string) fileRow {
	name := d.Annotations[v1.AnnotationTitle]
	if name == "" {
		name = fallback
	}
	return fileRow{
		Name: name, MediaType: d.MediaType, Size: d.Size,
		URL: "/ui/download/" + repo + "@" + manifest.String() + "/" + d.Digest.String(),
	}
}

func (s *server) linkRow(repo string, d v1.Descriptor) linkRow {
	l := linkRow{
		Digest: d.Digest, Short: shortDigest(d.Digest), URL: repoURL(repo + "@" + d.Digest.String()), MediaType: d.MediaType,
		Type: d.ArtifactType, Size: d.Size,
	}
	if d.Platform != nil {
		l.Platform = d.Platform.OS + "/" + d.Platform.Architecture
	}
	return l
}
