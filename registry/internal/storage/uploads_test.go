package storage

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/opencontainers/go-digest"
)

func readBlob(t *testing.T, s Store, repo string, d digest.Digest) []byte {
	t.Helper()
	b, err := s.OpenBlob(repo, d)
	must(t, err)
	defer b.Close()
	data, err := io.ReadAll(b)
	must(t, err)
	if int64(len(data)) != b.Size {
		t.Errorf("blob size %d, read %d bytes", b.Size, len(data))
	}
	return data
}

func countFiles(t *testing.T, dir string) int {
	t.Helper()
	n := 0
	filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func TestUploadInChunks(t *testing.T) {
	s := newFS(t, Options{})
	id, err := s.StartUpload("mercy/base", "")
	must(t, err)
	n, err := s.AppendUpload("mercy/base", id, 0, strings.NewReader("hello "))
	must(t, err)
	if n != 6 {
		t.Fatalf("size %d", n)
	}
	n, err = s.AppendUpload("mercy/base", id, -1, strings.NewReader("world"))
	must(t, err)
	if n != 11 {
		t.Fatalf("size %d", n)
	}
	if _, err := s.AppendUpload("mercy/base", id, 3, strings.NewReader("x")); !errors.Is(err, ErrUploadRange) {
		t.Fatalf("wrong offset: %v", err)
	}
	d := digest.FromString("hello world")
	must(t, s.FinishUpload("mercy/base", id, d))
	if got := readBlob(t, s, "mercy/base", d); string(got) != "hello world" {
		t.Fatalf("got %q", got)
	}
	if _, err := s.UploadSize("mercy/base", id); !errors.Is(err, ErrUploadUnknown) {
		t.Fatalf("a finished session should be gone: %v", err)
	}
}

func TestEmptyBlob(t *testing.T) {
	s := newFS(t, Options{})
	d := putBlob(t, s, "a", nil)
	if got := readBlob(t, s, "a", d); len(got) != 0 {
		t.Fatalf("got %q", got)
	}
}

func TestDigestMismatchStoresNothing(t *testing.T) {
	s := newFS(t, Options{})
	id, err := s.StartUpload("a", "")
	must(t, err)
	_, err = s.AppendUpload("a", id, -1, strings.NewReader("data"))
	must(t, err)
	wrong := digest.FromString("other")
	if err := s.FinishUpload("a", id, wrong); !errors.Is(err, ErrDigestInvalid) {
		t.Fatalf("got %v", err)
	}
	if _, err := s.OpenBlob("a", wrong); !errors.Is(err, ErrBlobUnknown) {
		t.Fatalf("got %v", err)
	}
	if _, err := s.UploadSize("a", id); !errors.Is(err, ErrUploadUnknown) {
		t.Fatalf("session should be removed: %v", err)
	}
	if n := countFiles(t, filepath.Join(s.root, "blobs")); n != 0 {
		t.Fatalf("%d files in blobs/", n)
	}
	if n := countFiles(t, filepath.Join(s.root, "uploads")); n != 0 {
		t.Fatalf("%d files in uploads/", n)
	}
}

func TestMalformedDigestKeepsSession(t *testing.T) {
	s := newFS(t, Options{})
	id, _ := s.StartUpload("a", "")
	if err := s.FinishUpload("a", id, "sha1:abc"); !errors.Is(err, ErrDigestInvalid) {
		t.Fatalf("got %v", err)
	}
	if _, err := s.UploadSize("a", id); err != nil {
		t.Fatalf("session should remain: %v", err)
	}
}

func TestUploadAlgorithms(t *testing.T) {
	s := newFS(t, Options{})
	if _, err := s.StartUpload("a", "md5"); !errors.Is(err, ErrDigestInvalid) {
		t.Fatalf("got %v", err)
	}
	// Started as sha512 and finished as sha512: the running hash is used.
	id, err := s.StartUpload("a", digest.SHA512)
	must(t, err)
	_, err = s.AppendUpload("a", id, -1, strings.NewReader("abc"))
	must(t, err)
	d512 := digest.SHA512.FromString("abc")
	must(t, s.FinishUpload("a", id, d512))
	readBlob(t, s, "a", d512)

	// Started as sha256, finished with a sha512 digest: the file is hashed again.
	id, err = s.StartUpload("a", "")
	must(t, err)
	_, err = s.AppendUpload("a", id, -1, strings.NewReader("def"))
	must(t, err)
	d := digest.SHA512.FromString("def")
	must(t, s.FinishUpload("a", id, d))
	readBlob(t, s, "a", d)

	// A mismatch with the other algorithm is also refused.
	id, _ = s.StartUpload("a", "")
	s.AppendUpload("a", id, -1, strings.NewReader("ghi"))
	if err := s.FinishUpload("a", id, digest.SHA512.FromString("nope")); !errors.Is(err, ErrDigestInvalid) {
		t.Fatalf("got %v", err)
	}
}

func TestUploadBelongsToOneRepository(t *testing.T) {
	s := newFS(t, Options{})
	id, err := s.StartUpload("a", "")
	must(t, err)
	if _, err := s.UploadSize("b", id); !errors.Is(err, ErrUploadUnknown) {
		t.Errorf("UploadSize: %v", err)
	}
	if _, err := s.AppendUpload("b", id, -1, strings.NewReader("x")); !errors.Is(err, ErrUploadUnknown) {
		t.Errorf("AppendUpload: %v", err)
	}
	if err := s.FinishUpload("b", id, digest.FromString("")); !errors.Is(err, ErrUploadUnknown) {
		t.Errorf("FinishUpload: %v", err)
	}
	if err := s.CancelUpload("b", id); !errors.Is(err, ErrUploadUnknown) {
		t.Errorf("CancelUpload: %v", err)
	}
	if _, err := s.UploadSize("a", id); err != nil {
		t.Errorf("the owner lost its upload: %v", err)
	}
	// Nested names are different repositories too.
	if _, err := s.UploadSize("a/b", id); !errors.Is(err, ErrUploadUnknown) {
		t.Errorf("nested: %v", err)
	}
}

func TestCancelUpload(t *testing.T) {
	s := newFS(t, Options{})
	id, _ := s.StartUpload("a", "")
	must(t, s.CancelUpload("a", id))
	if err := s.CancelUpload("a", id); !errors.Is(err, ErrUploadUnknown) {
		t.Fatalf("got %v", err)
	}
	if n := countFiles(t, filepath.Join(s.root, "uploads")); n != 0 {
		t.Fatalf("%d files left", n)
	}
}

func TestOpenTwiceIsRefusedUntilClose(t *testing.T) {
	root := t.TempDir()
	s := openAt(t, root, Options{})
	if _, err := Open(root, Options{}); err == nil {
		t.Fatal("a second Open should fail")
	}
	must(t, s.Close())
	must(t, s.Close())
	s2, err := Open(root, Options{})
	must(t, err)
	s2.Close()
}

func TestRestartMidUpload(t *testing.T) {
	root := t.TempDir()
	s := openAt(t, root, Options{})
	id, err := s.StartUpload("a", "")
	must(t, err)
	_, err = s.AppendUpload("a", id, -1, strings.NewReader("first half, "))
	must(t, err)
	must(t, s.Close())

	s2 := openAt(t, root, Options{})
	size, err := s2.UploadSize("a", id)
	must(t, err)
	if size != 12 {
		t.Fatalf("size after restart %d", size)
	}
	if _, err := s2.AppendUpload("a", id, 5, strings.NewReader("x")); !errors.Is(err, ErrUploadRange) {
		t.Fatalf("got %v", err)
	}
	_, err = s2.AppendUpload("a", id, 12, strings.NewReader("second half"))
	must(t, err)
	d := digest.FromString("first half, second half")
	must(t, s2.FinishUpload("a", id, d))
	readBlob(t, s2, "a", d)
}

func TestRestartThenFinishWithOtherAlgorithm(t *testing.T) {
	root := t.TempDir()
	s := openAt(t, root, Options{})
	id, _ := s.StartUpload("a", digest.SHA512)
	s.AppendUpload("a", id, -1, strings.NewReader("part"))
	s.Close()
	s2 := openAt(t, root, Options{})
	d := digest.SHA512.FromString("part")
	must(t, s2.FinishUpload("a", id, d))
	readBlob(t, s2, "a", d)
}

type brokenReader struct {
	data []byte
	err  error
}

func (r *brokenReader) Read(p []byte) (int, error) {
	if len(r.data) == 0 {
		return 0, r.err
	}
	n := copy(p, r.data)
	r.data = r.data[n:]
	return n, nil
}

func TestInterruptedReaderThenResume(t *testing.T) {
	s := newFS(t, Options{})
	id, _ := s.StartUpload("a", "")
	full := bytes.Repeat([]byte("0123456789"), 1000)
	cut := 4321
	got, err := s.AppendUpload("a", id, -1, &brokenReader{data: full[:cut], err: errors.New("connection reset")})
	if err == nil {
		t.Fatal("expected the read error")
	}
	if got != int64(cut) {
		t.Fatalf("reported size %d, want %d", got, cut)
	}
	size, err := s.UploadSize("a", id)
	must(t, err)
	if size != int64(cut) {
		t.Fatalf("UploadSize %d, want %d", size, cut)
	}
	// The client resumes from the size the registry reports.
	_, err = s.AppendUpload("a", id, size, bytes.NewReader(full[cut:]))
	must(t, err)
	d := digest.FromBytes(full)
	must(t, s.FinishUpload("a", id, d))
	if !bytes.Equal(readBlob(t, s, "a", d), full) {
		t.Fatal("content differs")
	}
}

func TestHashRebuiltAfterError(t *testing.T) {
	s := newFS(t, Options{})
	id, _ := s.StartUpload("a", "")
	s.AppendUpload("a", id, -1, &brokenReader{data: []byte("abc"), err: errors.New("boom")})
	sess := s.entry(id)
	if sess.hash == nil || sess.size != 3 {
		// restore ran right after the failure and matches the file
		t.Fatalf("state does not match the file: %+v", sess)
	}
}

func TestMaxUpload(t *testing.T) {
	s := newFS(t, Options{MaxUpload: 10})
	id, _ := s.StartUpload("a", "")
	_, err := s.AppendUpload("a", id, -1, strings.NewReader("12345"))
	must(t, err)
	if _, err := s.AppendUpload("a", id, -1, strings.NewReader("1234567")); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("got %v", err)
	}
	if _, err := s.UploadSize("a", id); !errors.Is(err, ErrUploadUnknown) {
		t.Fatalf("session should be removed: %v", err)
	}
	if n := countFiles(t, filepath.Join(s.root, "uploads")); n != 0 {
		t.Fatalf("%d files left", n)
	}
	// Exactly the limit is fine.
	putBlob(t, s, "a", []byte("1234567890"))
}

func TestDiskFullAtStart(t *testing.T) {
	s := newFS(t, Options{MinFree: 100})
	s.free = func() (int64, error) { return 50, nil }
	if _, err := s.StartUpload("a", ""); !errors.Is(err, ErrDiskFull) {
		t.Fatalf("got %v", err)
	}
}

func TestDiskFullWhileWriting(t *testing.T) {
	s := newFS(t, Options{MinFree: 100})
	calls := 0
	s.free = func() (int64, error) {
		calls++
		if calls > 2 { // start, append start, then the first periodic check fails
			return 0, nil
		}
		return 1 << 40, nil
	}
	id, err := s.StartUpload("a", "")
	must(t, err)
	data := io.LimitReader(zeros{}, 70<<20)
	size, err := s.AppendUpload("a", id, -1, data)
	if !errors.Is(err, ErrDiskFull) {
		t.Fatalf("got %v", err)
	}
	if size != 0 {
		t.Fatalf("reported %d bytes of an upload that is gone", size)
	}
	// The data goes too. Otherwise it would hold the space that blocks the next upload.
	if _, err := s.UploadSize("a", id); !errors.Is(err, ErrUploadUnknown) {
		t.Fatalf("the partial upload is still there: %v", err)
	}
}

type zeros struct{}

func (zeros) Read(p []byte) (int, error) { clear(p); return len(p), nil }

func TestSharedBlobsAcrossRepositories(t *testing.T) {
	s := newFS(t, Options{})
	d := putBlob(t, s, "mercy/base", []byte("layer"))
	if _, err := s.OpenBlob("mercy/apps/x", d); !errors.Is(err, ErrBlobUnknown) {
		t.Fatalf("another repository sees the blob: %v", err)
	}
	if err := s.MountBlob("mercy/apps/x", "elsewhere", d); !errors.Is(err, ErrBlobUnknown) {
		t.Fatalf("mount from a repository without it: %v", err)
	}
	must(t, s.MountBlob("mercy/apps/x", "mercy/base", d))
	readBlob(t, s, "mercy/apps/x", d)
	// Pushing the same bytes to a third repository still stores them once.
	putBlob(t, s, "third", []byte("layer"))
	if n := countFiles(t, filepath.Join(s.root, "blobs")); n != 1 {
		t.Fatalf("%d byte files, want 1", n)
	}
	// Deleting one link leaves the others.
	must(t, s.DeleteBlob("mercy/base", d))
	if _, err := s.OpenBlob("mercy/base", d); !errors.Is(err, ErrBlobUnknown) {
		t.Fatalf("got %v", err)
	}
	readBlob(t, s, "mercy/apps/x", d)
	if err := s.DeleteBlob("mercy/base", d); !errors.Is(err, ErrBlobUnknown) {
		t.Fatalf("second delete: %v", err)
	}
}

func TestBlobSeekAndModified(t *testing.T) {
	s := newFS(t, Options{})
	d := putBlob(t, s, "a", []byte("0123456789"))
	b, err := s.OpenBlob("a", d)
	must(t, err)
	defer b.Close()
	b.Seek(5, io.SeekStart)
	rest, _ := io.ReadAll(b)
	if string(rest) != "56789" || b.Size != 10 || b.Modified.IsZero() {
		t.Fatalf("rest %q size %d modified %v", rest, b.Size, b.Modified)
	}
}

func TestConcurrentUploadsOfTheSameBlob(t *testing.T) {
	s := newFS(t, Options{})
	data := bytes.Repeat([]byte("same bytes "), 50000)
	d := digest.FromBytes(data)
	var wg sync.WaitGroup
	errs := make(chan error, 16)
	for i := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			repo := []string{"a", "b", "c/d", "a"}[i%4]
			id, err := s.StartUpload(repo, "")
			if err != nil {
				errs <- err
				return
			}
			if _, err := s.AppendUpload(repo, id, -1, bytes.NewReader(data)); err != nil {
				errs <- err
				return
			}
			errs <- s.FinishUpload(repo, id, d)
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		must(t, err)
	}
	if n := countFiles(t, filepath.Join(s.root, "blobs")); n != 1 {
		t.Fatalf("%d byte files, want 1", n)
	}
	if n := countFiles(t, filepath.Join(s.root, "uploads")); n != 0 {
		t.Fatalf("%d upload files left", n)
	}
	for _, repo := range []string{"a", "b", "c/d"} {
		if got := readBlob(t, s, repo, d); !bytes.Equal(got, data) {
			t.Fatalf("%s: content differs", repo)
		}
	}
}

func TestConcurrentAppendsToOneUploadAreSerialised(t *testing.T) {
	s := newFS(t, Options{})
	id, _ := s.StartUpload("a", "")
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s.AppendUpload("a", id, -1, strings.NewReader("0123456789"))
		}()
	}
	wg.Wait()
	size, _ := s.UploadSize("a", id)
	if size != 80 {
		t.Fatalf("size %d", size)
	}
	// The hash and file agree whatever the order was.
	data, _ := os.ReadFile(filepath.Join(s.uploadDir(id), "data"))
	must(t, s.FinishUpload("a", id, digest.FromBytes(data)))
}

func TestCleanUploads(t *testing.T) {
	clk := newClock()
	s := newFS(t, Options{Now: clk.Now})
	old, _ := s.StartUpload("a", "")
	s.AppendUpload("a", old, -1, strings.NewReader("x"))
	clk.Add(25 * time.Hour)
	fresh, _ := s.StartUpload("a", "")
	// The fresh session's files were written at the real time, which the fake clock has
	// passed by 25 hours, so move its data to the clock's time.
	now := clk.Now()
	os.Chtimes(filepath.Join(s.uploadDir(fresh), "data"), now, now)

	removed, err := s.CleanUploads(24 * time.Hour)
	must(t, err)
	if removed != 1 {
		t.Fatalf("removed %d", removed)
	}
	if _, err := s.UploadSize("a", old); !errors.Is(err, ErrUploadUnknown) {
		t.Fatalf("old upload survived: %v", err)
	}
	if _, err := s.UploadSize("a", fresh); err != nil {
		t.Fatalf("fresh upload removed: %v", err)
	}
}

type blockedReader struct {
	started chan struct{}
	release chan struct{}
	done    bool
}

func (r *blockedReader) Read(p []byte) (int, error) {
	if r.done {
		return 0, io.EOF
	}
	r.done = true
	close(r.started)
	<-r.release
	return copy(p, "late"), nil
}

func TestCleanUploadsSkipsAnUploadBeingWritten(t *testing.T) {
	clk := newClock()
	s := newFS(t, Options{Now: clk.Now})
	id, _ := s.StartUpload("a", "")
	r := &blockedReader{started: make(chan struct{}), release: make(chan struct{})}
	done := make(chan error, 1)
	go func() {
		_, err := s.AppendUpload("a", id, -1, r)
		done <- err
	}()
	<-r.started
	clk.Add(48 * time.Hour)
	removed, err := s.CleanUploads(time.Hour)
	must(t, err)
	if removed != 0 {
		t.Fatalf("removed an upload that is being written")
	}
	close(r.release)
	must(t, <-done)
	size, err := s.UploadSize("a", id)
	must(t, err)
	if size != 4 {
		t.Fatalf("size %d", size)
	}
}

func TestUsage(t *testing.T) {
	s := newFS(t, Options{})
	putBlob(t, s, "a", []byte("12345"))
	id, _ := s.StartUpload("a", "")
	s.AppendUpload("a", id, -1, strings.NewReader("abc"))
	u, err := s.Usage()
	must(t, err)
	// 5 blob bytes, 3 upload bytes and the 1-byte repository file of the upload.
	if u.Used != 9 || u.Free <= 0 {
		t.Fatalf("%+v", u)
	}
}
