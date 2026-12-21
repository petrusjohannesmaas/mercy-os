package api

import "testing"

func TestParseRoute(t *testing.T) {
	const d = "sha256:0000000000000000000000000000000000000000000000000000000000000000"
	tests := []struct {
		path string
		want route
	}{
		{"/v2/", route{kind: kindBase}},
		{"/v2", route{kind: kindBase}},
		{"/v2/mercy/base/manifests/0.1.0", route{kindManifest, "mercy/base", "0.1.0"}},
		{"/v2/mercy/base/manifests/" + d, route{kindManifest, "mercy/base", d}},
		{"/v2/mercy/base/blobs/" + d, route{kindBlob, "mercy/base", d}},
		{"/v2/a/blobs/uploads/", route{kind: kindUploadStart, name: "a"}},
		{"/v2/a/blobs/uploads", route{kind: kindUploadStart, name: "a"}},
		{"/v2/a/b/blobs/uploads/abc123", route{kindUpload, "a/b", "abc123"}},
		{"/v2/a/tags/list", route{kind: kindTags, name: "a"}},
		{"/v2/a/b/c/tags/list", route{kind: kindTags, name: "a/b/c"}},
		{"/v2/a/referrers/" + d, route{kindReferrers, "a", d}},
		// Names that hold keywords: only the end of the path counts.
		{"/v2/blobs/manifests/blobs/" + d, route{kindBlob, "blobs/manifests", d}},
		{"/v2/manifests/blobs/uploads/", route{kind: kindUploadStart, name: "manifests"}},
		{"/v2/tags/list/tags/list", route{kind: kindTags, name: "tags/list"}},
		{"/v2/x/blobs/uploads/manifests/latest", route{kindManifest, "x/blobs/uploads", "latest"}},
		{"/v2/uploads/blobs/uploads/id", route{kindUpload, "uploads", "id"}},
		// Bad names still parse, so the store can answer NAME_INVALID.
		{"/v2/a/../b/manifests/x", route{kindManifest, "a/../b", "x"}},
		{"/v2/manifests/x", route{kindManifest, "", "x"}},
		{"/v2/A/b//manifests/x", route{kindManifest, "A/b/", "x"}},
		// Not routes.
		{"/", route{}},
		{"/v3/a/manifests/x", route{}},
		{"/v2/a", route{}},
		{"/v2/a/manifests/", route{}},
		{"/v2/a/blobs/", route{}},
		{"/v2/a/tags/other", route{}},
		{"/v2/a/blobs/uploads/id/extra", route{}},
		{"/v2/a/referrers/", route{}},
		{"/ui/", route{}},
	}
	for _, tt := range tests {
		if got := parseRoute(tt.path); got != tt.want {
			t.Errorf("parseRoute(%q) = %+v, want %+v", tt.path, got, tt.want)
		}
	}
}
