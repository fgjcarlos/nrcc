package handler

import (
	"context"
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/fgjcarlos/nrcc/internal/model"
	"github.com/fgjcarlos/nrcc/internal/service"
	"github.com/go-chi/chi/v5"
)

const (
	localLibraryRequestLimit int64 = 33 << 20
	localLibraryUploadLimit  int64 = 32 << 20
	localLibraryPartLimit          = 260
	localLibraryFileLimit          = 256
)

type LocalLibraryHandler struct {
	svc *service.LocalLibraryService
}

func NewLocalLibraryHandler(svc *service.LocalLibraryService) *LocalLibraryHandler {
	return &LocalLibraryHandler{svc: svc}
}

func (h *LocalLibraryHandler) List(w http.ResponseWriter, _ *http.Request) {
	libraries, err := h.svc.List()
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "LOCAL_LIBRARY_ERROR", "Unable to list local libraries")
		return
	}
	model.RespondJSON(w, http.StatusOK, libraries)
}

func (h *LocalLibraryHandler) Register(w http.ResponseWriter, r *http.Request) {
	alias := chi.URLParam(r, "alias")
	scratch, err := os.MkdirTemp("", "nrcc-local-library-upload-")
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "LOCAL_LIBRARY_ERROR", "Unable to receive local library upload")
		return
	}
	defer func() {
		// Best-effort cleanup: a leftover scratch directory must not fail an otherwise successful upload.
		_ = os.RemoveAll(scratch)
	}()

	source, entryPoint, exposePackage, code, message := receiveLocalLibraryUpload(w, r, scratch)
	if code != 0 {
		responseCode := "INVALID_LOCAL_LIBRARY"
		if code == http.StatusRequestEntityTooLarge {
			responseCode = "UPLOAD_TOO_LARGE"
		} else if code >= http.StatusInternalServerError {
			responseCode = "LOCAL_LIBRARY_ERROR"
		}
		model.RespondError(w, code, responseCode, message)
		return
	}
	ctx, cancel := context.WithTimeout(service.WithApplyHTTPRequest(r.Context(), r), 5*time.Minute)
	defer cancel()
	if err := h.svc.RegisterWithOptions(ctx, alias, source, entryPoint, service.LocalLibraryOptions{ExposePackage: exposePackage}); err != nil {
		localLibraryServiceError(w, err)
		return
	}
	libraries, err := h.svc.List()
	if err != nil {
		model.RespondError(w, http.StatusInternalServerError, "LOCAL_LIBRARY_ERROR", "Library was registered but its details are unavailable")
		return
	}
	for _, library := range libraries {
		if library.Alias == alias {
			model.RespondJSON(w, http.StatusOK, library)
			return
		}
	}
	model.RespondError(w, http.StatusInternalServerError, "LOCAL_LIBRARY_ERROR", "Library was registered but its details are unavailable")
}

func (h *LocalLibraryHandler) Remove(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(service.WithApplyHTTPRequest(r.Context(), r), 5*time.Minute)
	defer cancel()
	if err := h.svc.Remove(ctx, chi.URLParam(r, "alias")); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			model.RespondError(w, http.StatusNotFound, "LOCAL_LIBRARY_NOT_FOUND", "Local library was not found")
			return
		}
		localLibraryServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func receiveLocalLibraryUpload(w http.ResponseWriter, r *http.Request, scratch string) (string, string, bool, int, string) {
	mediaType, params, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "multipart/form-data" {
		return "", "", false, http.StatusBadRequest, "Upload must use multipart form data"
	}
	if r.ContentLength > localLibraryRequestLimit {
		return "", "", false, http.StatusRequestEntityTooLarge, "Upload exceeds the request size limit"
	}
	r.Body = http.MaxBytesReader(w, r.Body, localLibraryRequestLimit)
	if params["boundary"] == "" {
		return "", "", false, http.StatusBadRequest, "Upload form is invalid"
	}
	reader := multipart.NewReader(r.Body, params["boundary"])
	fields := map[string]string{}
	var kind, entryPoint, source string
	var singleName string
	var files, parts, namedFileParts, pathFileParts int
	var total int64
	for {
		part, err := reader.NextPart()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", "", false, uploadErrorStatus(err), "Upload form is invalid or exceeds the size limit"
		}
		parts++
		if parts > localLibraryPartLimit {
			_ = part.Close()
			return "", "", false, http.StatusRequestEntityTooLarge, "Upload contains too many parts"
		}
		name := part.FormName()
		if name == "kind" || name == "entryPoint" || name == "exposePackage" {
			data, readErr := io.ReadAll(io.LimitReader(part, 1025))
			closeErr := part.Close()
			if readErr != nil || closeErr != nil {
				return "", "", false, uploadErrorStatus(errors.Join(readErr, closeErr)), "Upload form is invalid or exceeds the size limit"
			}
			if len(data) > 1024 {
				return "", "", false, http.StatusBadRequest, "Upload form is invalid"
			}
			if _, duplicate := fields[name]; duplicate {
				return "", "", false, http.StatusBadRequest, "Upload form contains duplicate fields"
			}
			if name == "exposePackage" && string(data) != "true" && string(data) != "false" {
				return "", "", false, http.StatusBadRequest, "exposePackage must be true or false"
			}
			fields[name] = string(data)
			continue
		}
		var relative string
		switch {
		case name == "file":
			namedFileParts++
			singleName = path.Base(strings.ReplaceAll(part.FileName(), "\\", "/"))
			ext := strings.ToLower(filepath.Ext(singleName))
			if ext != ".js" && ext != ".cjs" && ext != ".mjs" && ext != ".json" && ext != ".zip" {
				_ = part.Close()
				return "", "", false, http.StatusBadRequest, "Uploaded file type is not supported"
			}
			if ext != ".zip" && !validLocalLibraryUploadPath(singleName) {
				_ = part.Close()
				return "", "", false, http.StatusBadRequest, "Uploaded file type is not supported"
			}
			relative = singleName
			if ext == ".zip" {
				relative = "upload.zip"
			}
		case strings.HasPrefix(name, "file:"):
			pathFileParts++
			relative = strings.TrimPrefix(name, "file:")
			if !validLocalLibraryUploadPath(relative) {
				_ = part.Close()
				return "", "", false, http.StatusBadRequest, "Uploaded file path is invalid"
			}
		default:
			_ = part.Close()
			return "", "", false, http.StatusBadRequest, "Upload contains an unsupported field"
		}
		files++
		if files > localLibraryFileLimit {
			_ = part.Close()
			return "", "", false, http.StatusRequestEntityTooLarge, "Upload contains too many files"
		}
		if name != "file" && !validLocalLibraryUploadPath(relative) {
			_ = part.Close()
			return "", "", false, http.StatusBadRequest, "Uploaded file path is invalid"
		}
		target := filepath.Join(scratch, filepath.FromSlash(relative))
		// #nosec G703 -- relative is validated by validLocalLibraryUploadPath (no "..", absolute, or escaping segments) before this join under the scratch root.
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			_ = part.Close()
			return "", "", false, http.StatusInternalServerError, "Unable to receive local library upload"
		}
		// #nosec G304 G703 -- target is the validated upload path under the os.MkdirTemp scratch root.
		out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
		if err != nil {
			_ = part.Close()
			return "", "", false, http.StatusBadRequest, "Upload contains a duplicate file path"
		}
		written, copyErr := io.Copy(out, io.LimitReader(part, localLibraryUploadLimit-total+1))
		closePartErr, closeFileErr := part.Close(), out.Close()
		if copyErr != nil || closePartErr != nil || closeFileErr != nil {
			return "", "", false, uploadErrorStatus(errors.Join(copyErr, closePartErr, closeFileErr)), "Upload form is invalid or exceeds the size limit"
		}
		total += written
		if total > localLibraryUploadLimit {
			return "", "", false, http.StatusRequestEntityTooLarge, "Upload exceeds the size limit"
		}
		if source == "" {
			source = target
		}
	}
	kind, entryPoint = fields["kind"], fields["entryPoint"]
	if kind != "single" && kind != "directory" && kind != "zip" {
		return "", "", false, http.StatusBadRequest, "Upload kind must be single, directory, or zip"
	}
	if files == 0 {
		return "", "", false, http.StatusBadRequest, "Upload must contain at least one file"
	}
	if kind == "single" || kind == "zip" {
		if files != 1 || namedFileParts != 1 || pathFileParts != 0 || source == "" {
			return "", "", false, http.StatusBadRequest, "Single-file and ZIP uploads require exactly one file part named file"
		}
		if kind == "zip" && filepath.Ext(source) != ".zip" {
			return "", "", false, http.StatusBadRequest, "ZIP uploads require a .zip file"
		}
		if kind == "single" {
			singleExt := strings.ToLower(filepath.Ext(singleName))
			if filepath.Ext(source) == ".zip" || (singleExt != ".js" && singleExt != ".cjs" && singleExt != ".mjs") {
				return "", "", false, http.StatusBadRequest, "Single uploads require a JavaScript file"
			}
			source = scratch
		}
	} else {
		if namedFileParts != 0 || pathFileParts != files {
			return "", "", false, http.StatusBadRequest, "Directory uploads require file:<relative path> parts"
		}
		source = scratch
	}
	return source, entryPoint, fields["exposePackage"] == "true", 0, ""
}

func validLocalLibraryUploadPath(name string) bool {
	if name == "" || len(name) > 512 || strings.ContainsAny(name, "\\:\x00") || strings.HasPrefix(name, "/") || path.IsAbs(name) {
		return false
	}
	clean := path.Clean(name)
	if clean != name || clean == "." || clean == ".." || strings.HasPrefix(clean, "../") {
		return false
	}
	for _, segment := range strings.Split(name, "/") {
		if segment == "" || segment == "." || segment == ".." {
			return false
		}
	}
	ext := strings.ToLower(filepath.Ext(name))
	return ext == ".js" || ext == ".cjs" || ext == ".mjs" || ext == ".json" || strings.EqualFold(filepath.Base(name), "package.json")
}

func uploadErrorStatus(err error) int {
	var maxBytes *http.MaxBytesError
	if errors.As(err, &maxBytes) {
		return http.StatusRequestEntityTooLarge
	}
	return http.StatusBadRequest
}

func localLibraryServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrRestorePending):
		model.RespondError(w, http.StatusConflict, "RESTORE_PENDING", err.Error())
	case errors.Is(err, service.ErrInvalidLibraryAlias):
		model.RespondError(w, http.StatusBadRequest, "INVALID_LIBRARY_ALIAS", "Alias must be a valid JavaScript identifier")
	case errors.Is(err, service.ErrSourceRevisionMismatch), errors.Is(err, service.ErrApplyInFlight), errors.Is(err, service.ErrDataDirBusy):
		model.RespondError(w, http.StatusConflict, "LOCAL_LIBRARY_CONFLICT", "Local library settings changed or another operation is in progress")
	case errors.Is(err, service.ErrUnsupportedAdapter), strings.Contains(err.Error(), "not editable"):
		model.RespondError(w, http.StatusServiceUnavailable, "LOCAL_LIBRARY_UNAVAILABLE", "Local library management is unavailable for this settings configuration")
	case errors.Is(err, os.ErrNotExist):
		model.RespondError(w, http.StatusNotFound, "LOCAL_LIBRARY_NOT_FOUND", "Local library was not found")
	default:
		model.RespondError(w, http.StatusBadRequest, "INVALID_LOCAL_LIBRARY", "Local library was rejected; check the alias, upload, entry point, and settings collision")
	}
}
