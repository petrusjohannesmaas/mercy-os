package storage

import (
	_ "crypto/sha256" // registers the hash for go-digest
	_ "crypto/sha512"
	"regexp"

	"github.com/opencontainers/go-digest"
)

const maxNameLength = 255

// These are the patterns from the OCI distribution spec. A valid name can never hold "..",
// a leading slash or a component that starts with an underscore, so it cannot leave the
// storage directory or collide with the _blobs, _manifests and _tags folders.
var (
	nameRE = regexp.MustCompile(`^[a-z0-9]+(?:(?:\.|_|__|-+)[a-z0-9]+)*(?:/[a-z0-9]+(?:(?:\.|_|__|-+)[a-z0-9]+)*)*$`)
	tagRE  = regexp.MustCompile(`^[a-zA-Z0-9_][a-zA-Z0-9._-]{0,127}$`)
	idRE   = regexp.MustCompile(`^[0-9a-f]{32}$`)
)

func checkName(repo string) error {
	if len(repo) > maxNameLength || !nameRE.MatchString(repo) {
		return ErrNameInvalid
	}
	return nil
}

func checkTag(tag string) error {
	if !tagRE.MatchString(tag) {
		return ErrTagInvalid
	}
	return nil
}

func checkAlgorithm(a digest.Algorithm) error {
	if a != digest.SHA256 && a != digest.SHA512 {
		return ErrDigestInvalid
	}
	return nil
}

// checkDigest accepts only well-formed sha256 and sha512 digests.
func checkDigest(d digest.Digest) error {
	if d.Validate() != nil {
		return ErrDigestInvalid
	}
	return checkAlgorithm(d.Algorithm())
}
