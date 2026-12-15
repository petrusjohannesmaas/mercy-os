package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/petrusjohannesmaas/mercy-os/registry/internal/storage"
)

// Errors the API itself raises, for problems the store never sees.
var (
	errUnsupportedType = errors.New("unsupported manifest media type")
	errBadUpload       = errors.New("invalid upload request")
	errLengthRequired  = errors.New("a chunk with a Content-Range needs a Content-Length")
	errBadPagination   = errors.New("n must be a whole number of 0 or more")
)

// errorTable is the one place where errors become HTTP statuses and spec codes. The first
// match wins.
var errorTable = []struct {
	target error
	status int
	code   string
}{
	{storage.ErrNameInvalid, http.StatusBadRequest, "NAME_INVALID"},
	{storage.ErrTagInvalid, http.StatusNotFound, "MANIFEST_UNKNOWN"},
	{storage.ErrDigestInvalid, http.StatusBadRequest, "DIGEST_INVALID"},
	{storage.ErrNameUnknown, http.StatusNotFound, "NAME_UNKNOWN"},
	{storage.ErrBlobUnknown, http.StatusNotFound, "BLOB_UNKNOWN"},
	{storage.ErrManifestUnknown, http.StatusNotFound, "MANIFEST_UNKNOWN"},
	{storage.ErrManifestInvalid, http.StatusBadRequest, "MANIFEST_INVALID"},
	{storage.ErrManifestBlobUnknown, http.StatusBadRequest, "MANIFEST_BLOB_UNKNOWN"},
	{storage.ErrUploadUnknown, http.StatusNotFound, "BLOB_UPLOAD_UNKNOWN"},
	{storage.ErrUploadRange, http.StatusRequestedRangeNotSatisfiable, "BLOB_UPLOAD_INVALID"},
	{storage.ErrTooLarge, http.StatusRequestEntityTooLarge, "SIZE_INVALID"},
	{storage.ErrDiskFull, http.StatusInsufficientStorage, "DENIED"},
	{storage.ErrInUse, http.StatusConflict, "DENIED"},
	{errUnsupportedType, http.StatusUnsupportedMediaType, "MANIFEST_INVALID"},
	{errBadUpload, http.StatusBadRequest, "BLOB_UPLOAD_INVALID"},
	{errLengthRequired, http.StatusLengthRequired, "BLOB_UPLOAD_INVALID"},
	{errBadPagination, http.StatusBadRequest, "PAGINATION_NUMBER_INVALID"},
}

type errorBody struct {
	Errors []errorItem `json:"errors"`
}

type errorItem struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(errorBody{Errors: []errorItem{{Code: code, Message: message}}})
}

// fail answers with the error that matches err. Errors it does not know are logged and
// answered with a plain 500, so no file path reaches the client.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	for _, e := range errorTable {
		if !errors.Is(err, e.target) {
			continue
		}
		writeError(w, e.status, e.code, clientMessage(err, e.target))
		return
	}
	s.log.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err.Error())
	writeError(w, http.StatusInternalServerError, "UNKNOWN", "internal error")
}

// clientMessage is the part of err that is safe to send. Wrapped errors add a detail the client
// needs. Joined ones also carry a failed clean-up, which may name a file.
func clientMessage(err, target error) string {
	if _, joined := err.(interface{ Unwrap() []error }); joined {
		return target.Error()
	}
	return err.Error()
}

func methodNotAllowed(w http.ResponseWriter, allow string) {
	w.Header().Set("Allow", allow)
	writeError(w, http.StatusMethodNotAllowed, "UNSUPPORTED", "this method is not supported on this path")
}

func notFound(w http.ResponseWriter) {
	writeError(w, http.StatusNotFound, "NOT_FOUND", "no such path")
}
