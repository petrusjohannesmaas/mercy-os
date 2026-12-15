package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/opencontainers/go-digest"
)

// GCOptions control CollectGarbage. Links and manifests younger than Grace are kept.
// Untagged also removes manifests that nothing needs.
type GCOptions struct {
	Grace    time.Duration
	Untagged bool
}

// GCResult counts what was removed. Manifests is the number of manifest links removed
// (only with Untagged). Blobs and Bytes count the files removed from blobs/, which hold
// blob and manifest bytes alike.
type GCResult struct {
	Manifests, Blobs int
	Bytes            int64
}

type gcManifest struct {
	modified time.Time
	content  Content
}

type gcRepo struct {
	name      string
	manifests map[digest.Digest]gcManifest
	tagged    map[digest.Digest]bool
	blobs     []link
}

// CollectGarbage removes what nothing refers to. It holds the store lock throughout.
// It first reads every manifest in every repository, and stops with an error, having
// deleted nothing, if one cannot be read or parsed.
func (f *FS) CollectGarbage(o GCOptions) (GCResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()

	names, err := f.allRepositories()
	if err != nil {
		return GCResult{}, err
	}
	repos := make([]*gcRepo, 0, len(names))
	for _, name := range names {
		r, err := f.loadForGC(name)
		if err != nil {
			return GCResult{}, err
		}
		repos = append(repos, r)
	}

	var res GCResult
	cutoff := f.now().Add(-o.Grace)
	for _, r := range repos {
		if o.Untagged {
			for _, d := range r.unneeded(cutoff) {
				if err := removeFile(f.linkPath(r.name, manifestsDir, d)); err != nil {
					return res, err
				}
				delete(r.manifests, d)
				res.Manifests++
			}
		}
		used := r.usedBlobs()
		for _, l := range r.blobs {
			if used[l.Digest] || l.Modified.After(cutoff) {
				continue
			}
			if err := removeFile(f.linkPath(r.name, blobsDir, l.Digest)); err != nil {
				return res, err
			}
		}
	}
	return res, f.sweepBytes(names, &res)
}

func (f *FS) loadForGC(name string) (*gcRepo, error) {
	r := &gcRepo{name: name, manifests: map[digest.Digest]gcManifest{}, tagged: map[digest.Digest]bool{}}
	links, err := listLinks(filepath.Join(f.repoDir(name), manifestsDir))
	if err != nil {
		return nil, err
	}
	for _, l := range links {
		m, err := f.readManifest(name, l.Digest)
		if err != nil {
			return nil, fmt.Errorf("garbage collection stopped, nothing was deleted: %w", err)
		}
		r.manifests[l.Digest] = gcManifest{l.Modified, m.Content}
	}
	if r.blobs, err = listLinks(filepath.Join(f.repoDir(name), blobsDir)); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(f.repoDir(name), tagsDir))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		if checkTag(e.Name()) != nil {
			continue
		}
		d, err := f.readTag(name, e.Name())
		if err != nil {
			return nil, fmt.Errorf("garbage collection stopped, nothing was deleted: %w", err)
		}
		r.tagged[d] = true
	}
	return r, nil
}

// unneeded lists the manifests to remove. A manifest stays when it has a tag or is newer
// than the cutoff. Then whatever a kept index lists, and whatever is attached to a kept
// manifest through its subject, stays too, until nothing more is added.
func (r *gcRepo) unneeded(cutoff time.Time) []digest.Digest {
	kept := map[digest.Digest]bool{}
	for d, m := range r.manifests {
		if r.tagged[d] || m.modified.After(cutoff) {
			kept[d] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for d, m := range r.manifests {
			if kept[d] {
				for _, child := range m.content.Manifests {
					if _, exists := r.manifests[child.Digest]; exists && !kept[child.Digest] {
						kept[child.Digest] = true
						changed = true
					}
				}
			} else if s := m.content.Subject; s != nil && kept[s.Digest] {
				kept[d] = true
				changed = true
			}
		}
	}
	var out []digest.Digest
	for d := range r.manifests {
		if !kept[d] {
			out = append(out, d)
		}
	}
	return out
}

// usedBlobs is every config and layer the remaining manifests name.
func (r *gcRepo) usedBlobs() map[digest.Digest]bool {
	used := map[digest.Digest]bool{}
	for _, m := range r.manifests {
		if m.content.Config != nil {
			used[m.content.Config.Digest] = true
		}
		for _, l := range m.content.Layers {
			used[l.Digest] = true
		}
	}
	return used
}

// sweepBytes deletes files in blobs/ that no repository links to, as a blob or a manifest.
func (f *FS) sweepBytes(repos []string, res *GCResult) error {
	linked := map[digest.Digest]bool{}
	for _, name := range repos {
		for _, kind := range []string{blobsDir, manifestsDir} {
			links, err := listLinks(filepath.Join(f.repoDir(name), kind))
			if err != nil {
				return err
			}
			for _, l := range links {
				linked[l.Digest] = true
			}
		}
	}
	root := filepath.Join(f.root, "blobs")
	var prefixes []string
	err := filepath.WalkDir(root, func(p string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		parts := strings.Split(rel, string(filepath.Separator))
		if e.IsDir() {
			if len(parts) == 2 {
				prefixes = append(prefixes, p)
			}
			return nil
		}
		if len(parts) != 3 {
			return nil
		}
		d := digest.NewDigestFromEncoded(digest.Algorithm(parts[0]), parts[2])
		if checkDigest(d) != nil || linked[d] {
			return nil
		}
		info, err := e.Info()
		if err != nil {
			return err
		}
		if err := os.Remove(p); err != nil {
			return err
		}
		res.Blobs++
		res.Bytes += info.Size()
		return nil
	})
	if err != nil {
		return err
	}
	for _, p := range prefixes {
		os.Remove(p) // only succeeds when empty
	}
	return nil
}
