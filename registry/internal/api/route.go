package api

import "strings"

type kind int

const (
	kindNone kind = iota
	kindBase
	kindBlob
	kindUploadStart
	kindUpload
	kindManifest
	kindTags
	kindReferrers
)

// route is what a request path asks for. For a blob, ref is its digest. For a manifest, it is
// a tag or a digest. For an upload, it is the session id.
type route struct {
	kind kind
	name string
	ref  string
}

// parseRoute reads the path from the end. Repository names hold slashes and may even contain
// words such as "blobs", so only the last few segments are keywords. The name is whatever
// comes before them. It is not checked here, the store does that.
func parseRoute(path string) route {
	if path == "/v2" || path == "/v2/" {
		return route{kind: kindBase}
	}
	rest, ok := strings.CutPrefix(path, "/v2/")
	if !ok {
		return route{}
	}
	segs := strings.Split(rest, "/")
	n := len(segs)
	name := func(drop int) string { return strings.Join(segs[:n-drop], "/") }
	last := segs[n-1]

	switch {
	case n >= 2 && segs[n-2] == "tags" && last == "list":
		return route{kind: kindTags, name: name(2)}
	case n >= 3 && last == "" && segs[n-2] == "uploads" && segs[n-3] == "blobs":
		return route{kind: kindUploadStart, name: name(3)}
	case n >= 2 && last == "uploads" && segs[n-2] == "blobs":
		return route{kind: kindUploadStart, name: name(2)}
	case n >= 3 && last != "" && segs[n-2] == "uploads" && segs[n-3] == "blobs":
		return route{kind: kindUpload, name: name(3), ref: last}
	case n >= 2 && last != "" && segs[n-2] == "manifests":
		return route{kind: kindManifest, name: name(2), ref: last}
	case n >= 2 && last != "" && segs[n-2] == "blobs":
		return route{kind: kindBlob, name: name(2), ref: last}
	case n >= 2 && last != "" && segs[n-2] == "referrers":
		return route{kind: kindReferrers, name: name(2), ref: last}
	}
	return route{}
}
