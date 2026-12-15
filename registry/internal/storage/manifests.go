package storage

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/opencontainers/go-digest"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"
)

const nondistributablePrefix = "application/vnd.oci.image.layer.nondistributable."

// readManifest loads a manifest the repository holds.
func (f *FS) readManifest(repo string, d digest.Digest) (Manifest, error) {
	mt, err := os.ReadFile(f.linkPath(repo, manifestsDir, d))
	if errors.Is(err, os.ErrNotExist) {
		return Manifest{}, ErrManifestUnknown
	}
	if err != nil {
		return Manifest{}, err
	}
	body, err := os.ReadFile(f.blobPath(d))
	if errors.Is(err, os.ErrNotExist) {
		return Manifest{}, ErrManifestUnknown
	}
	if err != nil {
		return Manifest{}, err
	}
	var c Content
	if err := json.Unmarshal(body, &c); err != nil {
		return Manifest{}, fmt.Errorf("manifest %s in %s cannot be parsed: %w", d, repo, err)
	}
	mediaType := strings.TrimSpace(string(mt))
	if c.MediaType == "" {
		c.MediaType = mediaType
	}
	return Manifest{Digest: d, MediaType: mediaType, Body: body, Content: c}, nil
}

func (f *FS) Manifest(repo, reference string) (Manifest, error) {
	if err := checkName(repo); err != nil {
		return Manifest{}, err
	}
	var d digest.Digest
	if strings.Contains(reference, ":") {
		d = digest.Digest(reference)
		if err := checkDigest(d); err != nil {
			return Manifest{}, err
		}
	} else {
		if err := checkTag(reference); err != nil {
			return Manifest{}, err
		}
		var err error
		if d, err = f.readTag(repo, reference); err != nil {
			return Manifest{}, err
		}
	}
	return f.readManifest(repo, d)
}

func (f *FS) PutManifest(repo string, put ManifestPut) (Manifest, error) {
	if err := checkName(repo); err != nil {
		return Manifest{}, err
	}
	for _, tag := range put.Tags {
		if err := checkTag(tag); err != nil {
			return Manifest{}, invalid("tag %q is not valid", tag)
		}
	}
	d, err := manifestDigest(put)
	if err != nil {
		return Manifest{}, err
	}
	c, err := parseManifest(put.MediaType, put.Body)
	if err != nil {
		return Manifest{}, err
	}

	if err := f.checkSpace(); err != nil {
		return Manifest{}, err
	}

	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.checkReferences(repo, c); err != nil {
		return Manifest{}, err
	}
	// Bytes first, then the link, then the tags, so a reader never finds a tag that
	// points at something missing. Bytes that are already there are written again, which
	// repairs a damaged file.
	if err := f.writeFile(f.blobPath(d), put.Body); err != nil {
		return Manifest{}, diskErr(err)
	}
	if err := f.writeFile(f.linkPath(repo, manifestsDir, d), []byte(put.MediaType)); err != nil {
		return Manifest{}, diskErr(err)
	}
	for _, tag := range put.Tags {
		if err := f.writeFile(f.tagPath(repo, tag), []byte(d.String())); err != nil {
			return Manifest{}, diskErr(err)
		}
	}
	return Manifest{Digest: d, MediaType: put.MediaType, Body: put.Body, Content: c}, nil
}

// manifestDigest hashes the body with the algorithm the client named, or sha256, and
// checks it against the client's digest.
func manifestDigest(put ManifestPut) (digest.Digest, error) {
	alg := digest.SHA256
	if put.Digest != "" {
		if err := checkDigest(put.Digest); err != nil {
			return "", err
		}
		alg = put.Digest.Algorithm()
	}
	d := alg.FromBytes(put.Body)
	if put.Digest != "" && d != put.Digest {
		return "", ErrDigestInvalid
	}
	return d, nil
}

func invalid(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrManifestInvalid, fmt.Sprintf(format, args...))
}

// parseManifest checks everything about a manifest that needs no disk.
func parseManifest(mediaType string, body []byte) (Content, error) {
	var c Content
	if err := json.Unmarshal(body, &c); err != nil {
		return c, invalid("the body is not valid JSON: %v", err)
	}
	if mediaType != v1.MediaTypeImageManifest && mediaType != v1.MediaTypeImageIndex {
		return c, invalid("media type %q is not supported", mediaType)
	}
	if c.MediaType != "" && c.MediaType != mediaType {
		return c, invalid("Content-Type %q and body mediaType %q differ", mediaType, c.MediaType)
	}
	c.MediaType = mediaType
	if c.SchemaVersion != 2 {
		return c, invalid("schemaVersion must be 2")
	}
	hasImageFields := c.Config != nil || c.Layers != nil
	hasIndexFields := c.Manifests != nil
	switch {
	case hasImageFields && hasIndexFields:
		return c, invalid("a manifest cannot have both image and index fields")
	case mediaType == v1.MediaTypeImageManifest && c.Config == nil:
		return c, invalid("an image manifest needs a config")
	case mediaType == v1.MediaTypeImageManifest && hasIndexFields:
		return c, invalid("an image manifest cannot have manifests")
	case mediaType == v1.MediaTypeImageIndex && hasImageFields:
		return c, invalid("an index cannot have a config or layers")
	}
	for _, desc := range allDescriptors(c) {
		if err := checkDigest(desc.Digest); err != nil {
			return c, invalid("descriptor digest %q is not valid", desc.Digest)
		}
		if desc.Size < 0 {
			return c, invalid("descriptor %s has a negative size", desc.Digest)
		}
	}
	if c.Subject != nil {
		if err := checkDigest(c.Subject.Digest); err != nil {
			return c, invalid("subject digest %q is not valid", c.Subject.Digest)
		}
	}
	return c, nil
}

// allDescriptors lists config, layers and index children, but not the subject.
func allDescriptors(c Content) []v1.Descriptor {
	var out []v1.Descriptor
	if c.Config != nil {
		out = append(out, *c.Config)
	}
	out = append(out, c.Layers...)
	return append(out, c.Manifests...)
}

// checkReferences makes sure what the manifest points at is in the repository, with the size
// it states. A subject may be missing, and so may layers that are not distributed.
func (f *FS) checkReferences(repo string, c Content) error {
	check := func(kind string, desc v1.Descriptor) error {
		info, err := os.Stat(f.blobPath(desc.Digest))
		if err != nil || !f.hasLink(repo, kind, desc.Digest) {
			return fmt.Errorf("%w: %s", ErrManifestBlobUnknown, desc.Digest)
		}
		if info.Size() != desc.Size {
			return invalid("%s is %d bytes, not %d", desc.Digest, info.Size(), desc.Size)
		}
		return nil
	}
	if c.Config != nil {
		if err := check(blobsDir, *c.Config); err != nil {
			return err
		}
	}
	for _, l := range c.Layers {
		if strings.HasPrefix(l.MediaType, nondistributablePrefix) {
			continue
		}
		if err := check(blobsDir, l); err != nil {
			return err
		}
	}
	for _, m := range c.Manifests {
		if err := check(manifestsDir, m); err != nil {
			return err
		}
	}
	return nil
}

func refersTo(c Content, d digest.Digest) bool {
	for _, desc := range allDescriptors(c) {
		if desc.Digest == d {
			return true
		}
	}
	return false
}

// usedByManifest reports whether another manifest in the repository refers to d. One that
// cannot be read might, so that is an error and nothing is deleted.
func (f *FS) usedByManifest(repo string, d digest.Digest) (bool, error) {
	links, err := listLinks(filepath.Join(f.repoDir(repo), manifestsDir))
	if err != nil {
		return false, err
	}
	for _, l := range links {
		if l.Digest == d {
			continue
		}
		m, err := f.readManifest(repo, l.Digest)
		if err != nil {
			// %v, because ErrManifestUnknown would say that d itself was not found.
			return false, fmt.Errorf("cannot tell what uses %s: %v", d, err)
		}
		if refersTo(m.Content, d) {
			return true, nil
		}
	}
	return false, nil
}

// DeleteManifest removes the tags first, then the link.
func (f *FS) DeleteManifest(repo string, d digest.Digest) error {
	if err := checkName(repo); err != nil {
		return err
	}
	if err := checkDigest(d); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.hasLink(repo, manifestsDir, d) {
		return ErrManifestUnknown
	}
	used, err := f.usedByManifest(repo, d)
	if err != nil {
		return err
	}
	if used {
		return ErrInUse
	}
	entries, err := os.ReadDir(filepath.Join(f.repoDir(repo), tagsDir))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	for _, e := range entries {
		if checkTag(e.Name()) != nil {
			continue
		}
		pointsTo, err := f.readTag(repo, e.Name())
		if err != nil {
			return err
		}
		if pointsTo == d {
			if err := removeFile(f.tagPath(repo, e.Name())); err != nil {
				return err
			}
		}
	}
	return removeFile(f.linkPath(repo, manifestsDir, d))
}

func (f *FS) DeleteTag(repo, tag string) error {
	if err := checkName(repo); err != nil {
		return err
	}
	if err := checkTag(tag); err != nil {
		return err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, err := os.Stat(f.tagPath(repo, tag)); errors.Is(err, os.ErrNotExist) {
		return ErrManifestUnknown
	}
	return removeFile(f.tagPath(repo, tag))
}

// Referrers scans the repository's manifests. A registry this size does not need an index.
func (f *FS) Referrers(repo string, d digest.Digest) ([]v1.Descriptor, error) {
	if err := checkName(repo); err != nil {
		return nil, err
	}
	if err := checkDigest(d); err != nil {
		return nil, err
	}
	links, err := listLinks(filepath.Join(f.repoDir(repo), manifestsDir))
	if err != nil {
		return nil, err
	}
	out := []v1.Descriptor{}
	for _, l := range links {
		m, err := f.readManifest(repo, l.Digest)
		if errors.Is(err, ErrManifestUnknown) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if m.Content.Subject == nil || m.Content.Subject.Digest != d {
			continue
		}
		artifactType := m.Content.ArtifactType
		if artifactType == "" && m.MediaType == v1.MediaTypeImageManifest && m.Content.Config != nil {
			artifactType = m.Content.Config.MediaType
		}
		out = append(out, v1.Descriptor{
			MediaType:    m.MediaType,
			ArtifactType: artifactType,
			Digest:       m.Digest,
			Size:         int64(len(m.Body)),
			Annotations:  m.Content.Annotations,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Digest < out[j].Digest })
	return out, nil
}
