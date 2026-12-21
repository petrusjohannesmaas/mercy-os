package storage

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"hash"
	"io"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"github.com/opencontainers/go-digest"
)

// spaceCheckEvery is how many bytes arrive between free-space checks during one write.
const spaceCheckEvery = 64 << 20

// session is the in-memory side of an upload. The files are the truth. hash and size only
// speed things up, and are thrown away (hash = nil) whenever they might disagree with the
// data file. The next call then rebuilds them by reading the file.
type session struct {
	mu   sync.Mutex
	alg  digest.Algorithm
	hash hash.Hash
	size int64
	gone bool
}

func newID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

func (f *FS) StartUpload(repo string, alg digest.Algorithm) (string, error) {
	if err := checkName(repo); err != nil {
		return "", err
	}
	if alg == "" {
		alg = digest.SHA256
	}
	if err := checkAlgorithm(alg); err != nil {
		return "", err
	}
	if err := f.checkSpace(); err != nil {
		return "", err
	}
	id, err := newID()
	if err != nil {
		return "", err
	}
	dir := f.uploadDir(id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	if err := f.createSession(dir, repo); err != nil {
		os.RemoveAll(dir)
		return "", diskErr(err)
	}
	s := f.entry(id)
	s.mu.Lock()
	s.alg, s.hash, s.size = alg, alg.Hash(), 0
	s.mu.Unlock()
	return id, nil
}

func (f *FS) createSession(dir, repo string) error {
	data, err := os.OpenFile(filepath.Join(dir, "data"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	if err := data.Close(); err != nil {
		return err
	}
	return f.writeFile(filepath.Join(dir, "repository"), []byte(repo))
}

// entry returns the in-memory session for an id, creating it when missing.
func (f *FS) entry(id string) *session {
	f.sessMu.Lock()
	defer f.sessMu.Unlock()
	s := f.sessions[id]
	if s == nil {
		s = &session{alg: digest.SHA256}
		f.sessions[id] = s
	}
	return s
}

// forget drops a session from memory.
func (f *FS) forget(id string, s *session) {
	f.sessMu.Lock()
	defer f.sessMu.Unlock()
	if f.sessions[id] == s {
		delete(f.sessions, id)
	}
}

// checkUpload makes sure the id is well formed and belongs to repo. The id is checked
// before it reaches a path.
func (f *FS) checkUpload(repo, id string) error {
	if err := checkName(repo); err != nil {
		return err
	}
	if !idRE.MatchString(id) {
		return ErrUploadUnknown
	}
	owner, err := os.ReadFile(filepath.Join(f.uploadDir(id), "repository"))
	if err != nil || string(owner) != repo {
		return ErrUploadUnknown
	}
	return nil
}

func (f *FS) session(repo, id string) (*session, error) {
	if err := f.checkUpload(repo, id); err != nil {
		return nil, err
	}
	return f.entry(id), nil
}

// removeSession deletes the upload from disk and memory. The caller holds s.mu.
func (f *FS) removeSession(id string, s *session) error {
	err := os.RemoveAll(f.uploadDir(id))
	s.gone = true
	s.hash = nil
	f.forget(id, s)
	return err
}

// restore rebuilds the running hash from the data file when it was thrown away.
func (f *FS) restore(id string, s *session) error {
	if s.hash != nil {
		return nil
	}
	h := s.alg.Hash()
	size, err := hashFile(filepath.Join(f.uploadDir(id), "data"), h)
	if errors.Is(err, os.ErrNotExist) {
		f.forget(id, s)
		return ErrUploadUnknown
	}
	if err != nil {
		return err
	}
	s.hash, s.size = h, size
	return nil
}

func hashFile(path string, h hash.Hash) (int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return 0, err
	}
	defer file.Close()
	return io.Copy(h, file)
}

func diskErr(err error) error {
	if errors.Is(err, syscall.ENOSPC) {
		return ErrDiskFull
	}
	return err
}

func (f *FS) UploadSize(repo, id string) (int64, error) {
	if err := f.checkUpload(repo, id); err != nil {
		return 0, err
	}
	// Reading the file size does not wait for a write that is in progress.
	info, err := os.Stat(filepath.Join(f.uploadDir(id), "data"))
	if errors.Is(err, os.ErrNotExist) {
		return 0, ErrUploadUnknown
	}
	if err != nil {
		return 0, err
	}
	return info.Size(), nil
}

func (f *FS) AppendUpload(repo, id string, offset int64, data io.Reader) (int64, error) {
	s, err := f.session(repo, id)
	if err != nil {
		return 0, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gone {
		return 0, ErrUploadUnknown
	}
	if err := f.restore(id, s); err != nil {
		return 0, err
	}
	if offset >= 0 && offset != s.size {
		return s.size, ErrUploadRange
	}
	werr := f.checkSpace()
	if werr == nil {
		werr = diskErr(f.appendData(id, s, data))
	}
	// Neither can be put right by sending more. Keeping the data would also hold on to the
	// space that the next upload needs.
	if errors.Is(werr, ErrTooLarge) || errors.Is(werr, ErrDiskFull) {
		return 0, errors.Join(werr, f.removeSession(id, s))
	}
	if werr != nil {
		// Some bytes may have reached the file. Throw the hash and size away so they are
		// rebuilt from the file, then report what is really on disk.
		s.hash = nil
		if err := f.restore(id, s); err != nil {
			return 0, err
		}
		return s.size, werr
	}
	return s.size, nil
}

// appendData copies data to the end of the data file while hashing it. It never holds more
// than one buffer in memory.
func (f *FS) appendData(id string, s *session, data io.Reader) error {
	file, err := os.OpenFile(filepath.Join(f.uploadDir(id), "data"), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return err
	}
	err = f.copyChunks(file, s, data)
	if cerr := file.Close(); err == nil {
		err = cerr
	}
	return err
}

func (f *FS) copyChunks(file *os.File, s *session, data io.Reader) error {
	buf := make([]byte, 256<<10)
	sinceCheck := 0
	for {
		n, rerr := data.Read(buf)
		if n > 0 {
			if f.opts.MaxUpload > 0 && s.size+int64(n) > f.opts.MaxUpload {
				return ErrTooLarge
			}
			if _, err := file.Write(buf[:n]); err != nil {
				return err
			}
			s.hash.Write(buf[:n])
			s.size += int64(n)
			sinceCheck += n
			if sinceCheck >= spaceCheckEvery {
				sinceCheck = 0
				if err := f.checkSpace(); err != nil {
					return err
				}
			}
		}
		if rerr == io.EOF {
			return nil
		}
		if rerr != nil {
			return rerr
		}
	}
}

func (f *FS) FinishUpload(repo, id string, d digest.Digest) error {
	s, err := f.session(repo, id)
	if err != nil {
		return err
	}
	// A malformed digest says nothing about the data, so the session stays.
	if err := checkDigest(d); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gone {
		return ErrUploadUnknown
	}
	dataPath := filepath.Join(f.uploadDir(id), "data")
	got, err := f.sum(s, dataPath, d.Algorithm())
	if errors.Is(err, os.ErrNotExist) {
		f.forget(id, s)
		return ErrUploadUnknown
	}
	if err != nil {
		return err
	}
	if got != d {
		return errors.Join(ErrDigestInvalid, f.removeSession(id, s))
	}
	if err := syncFile(dataPath); err != nil {
		return err
	}
	f.mu.Lock()
	err = f.commitBlob(repo, d, dataPath)
	f.mu.Unlock()
	if err != nil {
		return err
	}
	return f.removeSession(id, s)
}

// sum returns the digest of the data. It uses the running hash when that has the right
// algorithm, and reads the file again otherwise.
func (f *FS) sum(s *session, dataPath string, alg digest.Algorithm) (digest.Digest, error) {
	if s.hash != nil && s.alg == alg {
		return digest.NewDigest(alg, s.hash), nil
	}
	h := alg.Hash()
	if _, err := hashFile(dataPath, h); err != nil {
		return "", err
	}
	return digest.NewDigest(alg, h), nil
}

func syncFile(path string) error {
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer file.Close()
	return file.Sync()
}

// commitBlob moves a verified upload into blobs/ and links it to the repository. The
// caller holds f.mu. It replaces a file that is already there: the bytes are the same, unless
// the old file was damaged, and then this repairs it. Writing the link again also refreshes its
// time, which garbage collection reads.
func (f *FS) commitBlob(repo string, d digest.Digest, dataPath string) error {
	dst := f.blobPath(d)
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if err := os.Rename(dataPath, dst); err != nil {
		return err
	}
	if err := syncDir(filepath.Dir(dst)); err != nil {
		return err
	}
	return f.writeFile(f.linkPath(repo, blobsDir, d), nil)
}

func (f *FS) CancelUpload(repo, id string) error {
	s, err := f.session(repo, id)
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.gone {
		return ErrUploadUnknown
	}
	return f.removeSession(id, s)
}

// CleanUploads deletes uploads whose data has not been written for olderThan. An upload
// that is being written right now holds its lock, so it is skipped.
func (f *FS) CleanUploads(olderThan time.Duration) (int, error) {
	entries, err := os.ReadDir(filepath.Join(f.root, "uploads"))
	if err != nil {
		return 0, err
	}
	removed := 0
	for _, e := range entries {
		id := e.Name()
		if !e.IsDir() || !idRE.MatchString(id) {
			continue
		}
		s := f.entry(id)
		if !s.mu.TryLock() {
			continue
		}
		ok, err := f.removeIfIdle(id, s, olderThan)
		s.mu.Unlock()
		if err != nil {
			return removed, err
		}
		if ok {
			removed++
		}
	}
	return removed, nil
}

func (f *FS) removeIfIdle(id string, s *session, olderThan time.Duration) (bool, error) {
	if s.gone {
		return false, nil
	}
	// Judge by the data file, which changes with every write. Fall back to the folder.
	info, err := os.Stat(filepath.Join(f.uploadDir(id), "data"))
	if errors.Is(err, os.ErrNotExist) {
		info, err = os.Stat(f.uploadDir(id))
	}
	if errors.Is(err, os.ErrNotExist) {
		f.forget(id, s)
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if f.now().Sub(info.ModTime()) < olderThan {
		return false, nil
	}
	return true, f.removeSession(id, s)
}
