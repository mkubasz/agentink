package workspace

import (
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/mkubasz/agentink/internal/platform/activitylog"
	"github.com/mkubasz/agentink/internal/platform/api"
	"github.com/mkubasz/agentink/internal/platform/eventlog"
	"github.com/mkubasz/agentink/internal/platform/httpapi"
)

const maxAttachmentUploadBytes = 20 << 20 // 20 MiB

var (
	errInvalidAttachmentName = errors.New("invalid attachment name")
	errAttachmentTooLarge    = errors.New("attachment exceeds 20 MiB limit")
	errMissingFilePart       = errors.New("multipart field 'file' is required")

	safeFilenameRE = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)
)

// HandleUploadAttachment serves POST /v1/attachments.
func (svc *Service) HandleUploadAttachment(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxAttachmentUploadBytes+64<<10)

	if err := r.ParseMultipartForm(4 << 20); err != nil { //nolint:gosec // MaxBytesReader above caps the body
		if strings.Contains(err.Error(), "request body too large") {
			httpapi.WriteError(w, http.StatusRequestEntityTooLarge, errAttachmentTooLarge)

			return
		}

		httpapi.WriteError(w, http.StatusBadRequest, fmt.Errorf("parse multipart upload: %w", err))

		return
	}

	defer func() {
		if r.MultipartForm != nil {
			_ = r.MultipartForm.RemoveAll()
		}
	}()

	src, hdr, err := r.FormFile("file")
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, errMissingFilePart)

		return
	}

	defer func() { _ = src.Close() }()

	data, err := io.ReadAll(io.LimitReader(src, maxAttachmentUploadBytes+1))
	if err != nil {
		httpapi.WriteError(w, http.StatusBadRequest, fmt.Errorf("read upload: %w", err))

		return
	}

	if len(data) > maxAttachmentUploadBytes {
		httpapi.WriteError(w, http.StatusRequestEntityTooLarge, errAttachmentTooLarge)

		return
	}

	detectedType := detectAttachmentType(data, hdr.Filename, hdr.Header.Get("Content-Type"))
	safeName := sanitizeAttachmentName(hdr.Filename, detectedType)
	id := eventlog.NewID(time.Now())

	dir := filepath.Join(svc.dataDir, "attachments", id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		httpapi.WriteError(w, http.StatusInternalServerError, fmt.Errorf("create attachment dir: %w", err))

		return
	}

	dstPath := filepath.Join(dir, safeName)
	if err := os.WriteFile(dstPath, data, 0o600); err != nil { //nolint:gosec // safeName is a sanitized base name under a server-made id
		httpapi.WriteError(w, http.StatusInternalServerError, fmt.Errorf("write attachment: %w", err))

		return
	}

	absPath, err := filepath.Abs(dstPath)
	if err != nil {
		absPath = dstPath
	}

	httpapi.WriteJSON(w, http.StatusCreated, api.AttachmentResponse{
		ID:          id,
		Name:        safeName,
		Path:        absPath,
		URL:         fmt.Sprintf("/v1/attachments/%s/%s", url.PathEscape(id), url.PathEscape(safeName)),
		ContentType: detectedType,
		Size:        int64(len(data)),
		IsImage:     isSafeInlineImage(detectedType),
	})
}

// HandleGetAttachment serves GET /v1/attachments/{id}/{name}.
func (svc *Service) HandleGetAttachment(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	name := r.PathValue("name")

	if !activitylog.ValidID(id) || !isSafeStoredFilename(name) {
		httpapi.WriteError(w, http.StatusBadRequest, errInvalidAttachmentName)

		return
	}

	root := filepath.Join(svc.dataDir, "attachments")
	target := filepath.Join(root, id, name)

	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		http.NotFound(w, r)

		return
	}

	realTarget, err := filepath.EvalSymlinks(target)
	if err != nil || !pathWithinRoot(realTarget, realRoot) {
		http.NotFound(w, r)

		return
	}

	data, err := os.ReadFile(realTarget) //nolint:gosec // realTarget verified strictly within realRoot
	if err != nil {
		http.NotFound(w, r)

		return
	}

	ct := detectAttachmentType(data, name, "")

	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src 'self'; style-src 'none'; script-src 'none'")
	w.Header().Set("Cache-Control", "private, max-age=3600")

	if isSafeInlineImage(ct) {
		w.Header().Set("Content-Type", ct)
		w.Header().Set("Content-Disposition", fmt.Sprintf("inline; filename=%q", name))
	} else {
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("Content-Disposition", fmt.Sprintf("attachment; filename=%q", name))
	}

	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data) //nolint:gosec // sandboxed local attachment with strict CSP and safe MIME handling
}

func detectAttachmentType(data []byte, filename, headerType string) string {
	sniffed := strings.ToLower(http.DetectContentType(data))

	// Never trust client Content-Type for HTML/SVG; prefer safe sniffed image types.
	if isSafeInlineImage(sniffed) {
		return sniffed
	}

	if ct := detectTypeByExt(filepath.Ext(filename), sniffed); ct != "" {
		return ct
	}

	if ct := detectSafeHeaderImageType(headerType, sniffed); ct != "" {
		return ct
	}

	return sniffed
}

func detectTypeByExt(ext, sniffed string) string {
	ext = strings.ToLower(ext)
	if ext == "" {
		return ""
	}

	byExt := stripMIMEParams(strings.ToLower(mime.TypeByExtension(ext)))
	if byExt == "" {
		return ""
	}

	if isSafeInlineImage(byExt) && strings.HasPrefix(sniffed, "image/") {
		return byExt
	}

	if byExt != "text/html" && byExt != "image/svg+xml" {
		return byExt
	}

	return ""
}

func detectSafeHeaderImageType(headerType, sniffed string) string {
	if headerType == "" || !strings.HasPrefix(sniffed, "image/") {
		return ""
	}

	ct := stripMIMEParams(strings.ToLower(headerType))
	if isSafeInlineImage(ct) {
		return ct
	}

	return ""
}

func stripMIMEParams(ct string) string {
	if idx := strings.Index(ct, ";"); idx > 0 {
		return strings.TrimSpace(ct[:idx])
	}

	return strings.TrimSpace(ct)
}

func isSafeInlineImage(ct string) bool {
	switch ct {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		return true
	default:
		return false
	}
}

func sanitizeAttachmentName(rawName, contentType string) string {
	base := filepath.Base(strings.TrimSpace(rawName))
	if base == "" || base == "." || base == "/" || base == ".." {
		base = "attachment"
	}

	ext := filepath.Ext(base)
	stem := strings.TrimSuffix(base, ext)
	stem = strings.Trim(safeFilenameRE.ReplaceAllString(stem, "-"), "-.")
	ext = strings.ToLower(safeFilenameRE.ReplaceAllString(ext, ""))

	if stem == "" {
		if isSafeInlineImage(contentType) {
			stem = "screenshot"
		} else {
			stem = "attachment"
		}
	}

	if len(stem) > 80 {
		stem = stem[:80]
	}

	if ext == "" || ext == "." {
		ext = defaultExtensionForMIME(contentType)
	}

	return stem + ext
}

func defaultExtensionForMIME(contentType string) string {
	switch contentType {
	case "image/png":
		return ".png"
	case "image/jpeg":
		return ".jpg"
	case "image/webp":
		return ".webp"
	case "image/gif":
		return ".gif"
	case "application/pdf":
		return ".pdf"
	case "application/json":
		return ".json"
	case "text/plain":
		return ".txt"
	default:
		return ".bin"
	}
}

func isSafeStoredFilename(name string) bool {
	if name == "" || name == "." || name == ".." {
		return false
	}

	if filepath.Base(name) != name || strings.ContainsAny(name, `/\`) {
		return false
	}

	return !safeFilenameRE.MatchString(name)
}
