package storage

import (
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/opencontainers/go-digest"
)

// Folder names inside a repository. They start with an underscore so no repository name
// can match them.
const (
	blobsDir     = "_blobs"
	manifestsDir = "_manifests"
	tagsDir      = "_tags"
)

// tmpPrefix starts the name of a file that is still being written. No tag, digest or
// repository name can start with a dot.
const tmpPrefix = ".tmp-"

// Options configure Open. A zero MaxUpload or MinFree means no limit.
type Options struct {
	MaxUpload int64            // largest upload in bytes
	MinFree   int64            // uploads stop when the disk has less free space than this
	Now       func() time.Time // the clock, for tests
}

// FS is a Store that keeps everything as files under one directory.
type FS struct {
	root string
	opts Options
	lock *os.File

	// mu guards every change to links, tags, finished blobs and garbage collection.
	// Upload bytes are written outside it. Reads take no store lock.
	mu sync.Mutex

	sessMu   sync.Mutex
	sessions map[string]*session

	free func() (int64, error) // free disk space, replaceable in tests
}

var _ Store = (*FS)(nil)

// Open prepares the directory and takes the lock on it. A second process, or a second FS
// in this one, gets an error until Close is called.
func Open(root string, o Options) (*FS, error) {
	root, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	for _, dir := range []string{"blobs", "uploads", "repositories"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			return nil, err
		}
	}
	lock, err := os.OpenFile(filepath.Join(root, "lock"), os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, fmt.Errorf("storage directory %s is in use by another process", root)
		}
		return nil, err
	}
	// We hold the lock, so any temporary file was left by a crash.
	if err := removeTemporaryFiles(root); err != nil {
		lock.Close()
		return nil, err
	}
	f := &FS{root: root, opts: o, lock: lock, sessions: map[string]*session{}}
	f.free = func() (int64, error) {
		var st syscall.Statfs_t
		if err := syscall.Statfs(root, &st); err != nil {
			return 0, err
		}
		return int64(st.Bavail) * int64(st.Bsize), nil
	}
	return f, nil
}

func removeTemporaryFiles(root string) error {
	return filepath.WalkDir(root, func(p string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !e.IsDir() && strings.HasPrefix(e.Name(), tmpPrefix) {
			return os.Remove(p)
		}
		return nil
	})
}

// Close releases the lock on the directory. Calling it again does nothing.
func (f *FS) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.lock == nil {
		return nil
	}
	err := f.lock.Close()
	f.lock = nil
	return err
}

func (f *FS) now() time.Time {
	if f.opts.Now != nil {
		return f.opts.Now()
	}
	return time.Now()
}

// checkSpace fails when the disk has less free space than MinFree.
func (f *FS) checkSpace() error {
	if f.opts.MinFree <= 0 {
		return nil
	}
	free, err := f.free()
	if err != nil {
		return err
	}
	if free < f.opts.MinFree {
		return ErrDiskFull
	}
	return nil
}

// Paths. Callers check names, tags and digests first.

func (f *FS) blobPath(d digest.Digest) string {
	hex := d.Encoded()
	return filepath.Join(f.root, "blobs", string(d.Algorithm()), hex[:2], hex)
}

func (f *FS) repoDir(repo string) string {
	return filepath.Join(f.root, "repositories", filepath.FromSlash(repo))
}

func (f *FS) linkPath(repo, kind string, d digest.Digest) string {
	return filepath.Join(f.repoDir(repo), kind, string(d.Algorithm()), d.Encoded())
}

func (f *FS) tagPath(repo, tag string) string {
	return filepath.Join(f.repoDir(repo), tagsDir, tag)
}

func (f *FS) uploadDir(id string) string {
	return filepath.Join(f.root, "uploads", id)
}

func (f *FS) hasLink(repo, kind string, d digest.Digest) bool {
	_, err := os.Stat(f.linkPath(repo, kind, d))
	return err == nil
}

// writeFile writes data to a temporary file next to path, syncs it, renames it into place
// and syncs the directory. The file's modification time is set to the store's clock.
func (f *FS) writeFile(path string, data []byte) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, tmpPrefix+"*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	fail := func(err error) error {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		return fail(err)
	}
	if err := tmp.Chmod(0o644); err != nil {
		return fail(err)
	}
	if err := tmp.Sync(); err != nil {
		return fail(err)
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	now := f.now()
	if err := os.Chtimes(name, now, now); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, path); err != nil {
		os.Remove(name)
		return err
	}
	return syncDir(dir)
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// removeFile deletes a file and syncs its directory. A missing file is not an error.
func removeFile(path string) error {
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return syncDir(filepath.Dir(path))
}

type link struct {
	Digest   digest.Digest
	Modified time.Time
}

// listLinks reads a _blobs or _manifests folder. A missing folder is empty.
func listLinks(dir string) ([]link, error) {
	var out []link
	for _, alg := range []digest.Algorithm{digest.SHA256, digest.SHA512} {
		entries, err := os.ReadDir(filepath.Join(dir, string(alg)))
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for _, e := range entries {
			d := digest.NewDigestFromEncoded(alg, e.Name())
			if d.Validate() != nil { // a temporary file
				continue
			}
			info, err := e.Info()
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			out = append(out, link{d, info.ModTime()})
		}
	}
	return out, nil
}

func (f *FS) hasManifests(repo string) (bool, error) {
	links, err := listLinks(filepath.Join(f.repoDir(repo), manifestsDir))
	return len(links) > 0, err
}

// allRepositories finds every folder that holds links, with or without manifests. Names
// nest, so a folder can be a repository and also hold child repositories.
func (f *FS) allRepositories() ([]string, error) {
	var out []string
	err := f.walkRepos("", &out)
	sort.Strings(out)
	return out, err
}

func (f *FS) walkRepos(name string, out *[]string) error {
	entries, err := os.ReadDir(filepath.Join(f.root, "repositories", filepath.FromSlash(name)))
	if err != nil {
		return err
	}
	holdsLinks := false
	for _, e := range entries {
		n := e.Name()
		if n == blobsDir || n == manifestsDir || n == tagsDir {
			holdsLinks = true
		}
	}
	if name != "" && holdsLinks {
		*out = append(*out, name)
	}
	for _, e := range entries {
		n := e.Name()
		if !e.IsDir() || n[0] == '_' || n[0] == '.' {
			continue
		}
		child := path.Join(name, n)
		if checkName(child) != nil {
			continue
		}
		if err := f.walkRepos(child, out); err != nil {
			return err
		}
	}
	return nil
}

func (f *FS) Repositories() ([]string, error) {
	all, err := f.allRepositories()
	if err != nil {
		return nil, err
	}
	repos := []string{}
	for _, repo := range all {
		ok, err := f.hasManifests(repo)
		if err != nil {
			return nil, err
		}
		if ok {
			repos = append(repos, repo)
		}
	}
	return repos, nil
}

func (f *FS) Tags(repo string) ([]Tag, error) {
	if err := checkName(repo); err != nil {
		return nil, err
	}
	ok, err := f.hasManifests(repo)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, ErrNameUnknown
	}
	entries, err := os.ReadDir(filepath.Join(f.repoDir(repo), tagsDir))
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	tags := []Tag{}
	for _, e := range entries {
		if checkTag(e.Name()) != nil { // a temporary file
			continue
		}
		d, err := f.readTag(repo, e.Name())
		if errors.Is(err, ErrManifestUnknown) {
			continue
		}
		if err != nil {
			return nil, err
		}
		info, err := e.Info()
		if errors.Is(err, os.ErrNotExist) { // deleted while we were listing
			continue
		}
		if err != nil {
			return nil, err
		}
		tags = append(tags, Tag{Name: e.Name(), Digest: d, Updated: info.ModTime()})
	}
	return tags, nil
}

// readTag returns the digest a tag points to, or ErrManifestUnknown.
func (f *FS) readTag(repo, tag string) (digest.Digest, error) {
	b, err := os.ReadFile(f.tagPath(repo, tag))
	if errors.Is(err, os.ErrNotExist) {
		return "", ErrManifestUnknown
	}
	if err != nil {
		return "", err
	}
	d, err := digest.Parse(strings.TrimSpace(string(b)))
	if err != nil {
		return "", fmt.Errorf("tag %s in %s is damaged: %w", tag, repo, err)
	}
	return d, nil
}

func (f *FS) Usage() (Usage, error) {
	var used int64
	for _, dir := range []string{"blobs", "uploads"} {
		err := filepath.WalkDir(filepath.Join(f.root, dir), func(p string, e os.DirEntry, err error) error {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			if e.IsDir() {
				return nil
			}
			info, err := e.Info()
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			used += info.Size()
			return nil
		})
		if err != nil {
			return Usage{}, err
		}
	}
	free, err := f.free()
	if err != nil {
		return Usage{}, err
	}
	return Usage{Used: used, Free: free}, nil
}
