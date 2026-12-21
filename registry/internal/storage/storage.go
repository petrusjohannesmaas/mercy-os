// Package storage keeps artifacts as plain files in one directory.
package storage

import (
	"errors"
	"io"
	"time"

	"github.com/opencontainers/go-digest"
	v1 "github.com/opencontainers/image-spec/specs-go/v1"
)

// The errors a Store returns. The API turns each one into a code from the OCI spec.
var (
	ErrNameInvalid         = errors.New("invalid repository name")
	ErrTagInvalid          = errors.New("invalid tag")
	ErrDigestInvalid       = errors.New("invalid digest, or the data does not match it")
	ErrNameUnknown         = errors.New("repository not found")
	ErrBlobUnknown         = errors.New("blob not found in this repository")
	ErrManifestUnknown     = errors.New("manifest not found in this repository")
	ErrManifestInvalid     = errors.New("invalid manifest")
	ErrManifestBlobUnknown = errors.New("manifest refers to content that is not in this repository")
	ErrUploadUnknown       = errors.New("upload not found")
	ErrUploadRange         = errors.New("chunk does not start where the upload ends")
	ErrTooLarge            = errors.New("larger than the registry allows")
	ErrDiskFull            = errors.New("not enough free disk space")
	ErrInUse               = errors.New("still used by a manifest in this repository")
)

// Store is everything the API and the web pages may do with stored artifacts. Every method
// checks the names, tags and digests it is given.
type Store interface {
	// Repositories lists every repository that holds at least one manifest, sorted.
	Repositories() ([]string, error)
	// Tags lists a repository's tags, sorted by name.
	Tags(repo string) ([]Tag, error)
	// Usage reports the disk the store is on.
	Usage() (Usage, error)

	// Manifest finds a manifest by tag or digest.
	Manifest(repo, reference string) (Manifest, error)
	// PutManifest checks a manifest, stores it, then points the tags at it.
	PutManifest(repo string, put ManifestPut) (Manifest, error)
	// DeleteManifest removes a manifest and every tag that points at it.
	DeleteManifest(repo string, d digest.Digest) error
	DeleteTag(repo, tag string) error
	// Referrers lists the manifests whose subject is d. An unknown repository has none.
	Referrers(repo string, d digest.Digest) ([]v1.Descriptor, error)

	// OpenBlob opens a blob for reading. The caller closes it.
	OpenBlob(repo string, d digest.Digest) (*Blob, error)
	// MountBlob adds a blob that repository from holds to repo.
	MountBlob(repo, from string, d digest.Digest) error
	DeleteBlob(repo string, d digest.Digest) error

	// StartUpload opens an upload session and returns its id. algorithm is the one the
	// client says it will use, or empty for sha256.
	StartUpload(repo string, algorithm digest.Algorithm) (id string, err error)
	// UploadSize reports how many bytes have arrived.
	UploadSize(repo, id string) (int64, error)
	// AppendUpload adds data and returns the new size. A negative offset means "at the end".
	AppendUpload(repo, id string, offset int64, data io.Reader) (int64, error)
	// FinishUpload checks the data against d and turns it into a blob of repo.
	FinishUpload(repo, id string, d digest.Digest) error
	CancelUpload(repo, id string) error
}

type Tag struct {
	Name    string
	Digest  digest.Digest
	Updated time.Time
}

type Usage struct {
	Used int64 // bytes of blobs and unfinished uploads
	Free int64 // bytes left on the disk
}

// Manifest is a stored manifest. Body holds the exact bytes the client sent, and Content the
// parsed form.
type Manifest struct {
	Digest    digest.Digest
	MediaType string
	Body      []byte
	Content   Content
}

// Content is every field the registry reads from a manifest. An image manifest has Config and
// Layers, an index has Manifests.
type Content struct {
	SchemaVersion int               `json:"schemaVersion"`
	MediaType     string            `json:"mediaType"`
	ArtifactType  string            `json:"artifactType"`
	Config        *v1.Descriptor    `json:"config"`
	Layers        []v1.Descriptor   `json:"layers"`
	Manifests     []v1.Descriptor   `json:"manifests"`
	Subject       *v1.Descriptor    `json:"subject"`
	Annotations   map[string]string `json:"annotations"`
}

// ManifestPut is a manifest to store. Digest is empty when the client pushed by tag.
type ManifestPut struct {
	MediaType string
	Body      []byte
	Digest    digest.Digest
	Tags      []string
}

// Blob is an open blob.
type Blob struct {
	io.ReadSeekCloser
	Size     int64
	Modified time.Time
}
