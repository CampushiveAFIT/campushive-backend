package media

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"campus-hive/backend-go/internal/httpx"
	"campus-hive/backend-go/internal/identity"
	"campus-hive/backend-go/internal/ratelimit"
	"campus-hive/backend-go/internal/validate"

	"github.com/go-chi/chi/v5"
)

type Handler struct {
	service *Service
	limiter *ratelimit.Limiter
}

func NewHandler(service *Service, limiter *ratelimit.Limiter) *Handler {
	return &Handler{service: service, limiter: limiter}
}

func (h *Handler) RegisterAvatar(users chi.Router) {
	users.With(h.limit("media-avatar-grant", 30, time.Minute)).Post("/me/avatar-upload", h.createAvatarUpload)
	users.With(h.limit("media-avatar-complete", 60, time.Minute)).Post("/me/avatar-upload/complete", h.completeAvatarUpload)
	users.With(h.limit("media-avatar-delete", 30, time.Minute)).Delete("/me/avatar-upload/{id}", h.deleteUpload)
	users.Get("/me/avatar-upload/{id}", h.getUpload)
}

func (h *Handler) RegisterMedia(api chi.Router) {
	api.With(h.limit("media-upload-grant", 60, time.Minute)).Post("/uploads", h.createUpload)
	api.With(h.limit("media-upload-complete", 120, time.Minute)).Post("/uploads/{id}/complete", h.completeUpload)
	api.With(h.limit("media-upload-delete", 60, time.Minute)).Delete("/uploads/{id}", h.deleteUpload)
	api.Get("/uploads/{id}", h.getUpload)
}

func (h *Handler) RegisterPublic(api chi.Router, storage Storage) {
	api.Get("/media-files/{key}", h.serveFile)
	if local, ok := storage.(*Local); ok {
		api.Put("/media-storage/{key}", local.HandleUpload)
	}
}

func (h *Handler) limit(route string, limit int, window time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		if h.limiter == nil {
			return next
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			subject := identity.PrincipalFromRequest(r).Subject
			if subject == "" {
				subject = "anonymous"
			}
			result := h.limiter.Hit(r.Context(), ratelimit.UserKey(route, subject), limit, window)
			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(limit))
			w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(result.Remaining))
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(result.ResetAt.Unix(), 10))
			if !result.Allowed {
				httpx.WriteError(w, httpx.TooManyRequests("Too many requests. Please try again later."))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func uploadBaseURL(r *http.Request) string {
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	} else if proto := strings.TrimSpace(strings.Split(r.Header.Get("X-Forwarded-Proto"), ",")[0]); strings.EqualFold(proto, "https") {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = "localhost"
	}
	return scheme + "://" + host + "/api/v1"
}

func (h *Handler) createAvatarUpload(w http.ResponseWriter, r *http.Request) {
	h.createUploadWithPurpose(w, r, PurposeAvatar, false)
}

func (h *Handler) createUpload(w http.ResponseWriter, r *http.Request) {
	h.createUploadWithPurpose(w, r, "", true)
}

func (h *Handler) createUploadWithPurpose(w http.ResponseWriter, r *http.Request, fixedPurpose string, allowPurpose bool) {
	known := []string{"contentType", "sizeBytes"}
	if allowPurpose {
		known = append(known, "purpose")
	}
	body, err := httpx.DecodeBody(r, known...)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	var failures validate.Errors
	failures.Whitelist(body.Unknown())
	contentTypeField := body.String("contentType")
	contentType := strings.TrimSpace(contentTypeField.Value())
	if !contentTypeField.Present() || !contentTypeField.IsString || contentType == "" {
		failures.Add("contentType must be a non-empty string.")
	}
	purpose := fixedPurpose
	if allowPurpose {
		purposeField := body.String("purpose")
		purpose = strings.ToUpper(strings.TrimSpace(purposeField.Value()))
		if !purposeField.Present() || !purposeField.IsString || purpose == "" {
			failures.Add("purpose must be AVATAR, POST_IMAGE, or POST_VIDEO.")
		}
	}
	sizeBytes := int64(0)
	rawSize := body.Raw("sizeBytes")
	if len(rawSize) == 0 || string(rawSize) == "null" {
		failures.Add("sizeBytes must be a positive integer.")
	} else if err := json.Unmarshal(rawSize, &sizeBytes); err != nil || sizeBytes <= 0 {
		failures.Add("sizeBytes must be a positive integer.")
	}
	if err := failures.Err(); err != nil {
		httpx.WriteError(w, httpx.ValidationError(failures))
		return
	}
	ownerID := identity.PrincipalFromRequest(r).Subject
	grant, err := h.service.CreateUpload(r.Context(), ownerID, purpose, contentType, sizeBytes, uploadBaseURL(r))
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, grant)
}

func decodeUploadID(r *http.Request) (string, error) {
	body, err := httpx.DecodeBody(r, "uploadId")
	if err != nil {
		return "", err
	}
	var failures validate.Errors
	failures.Whitelist(body.Unknown())
	field := body.String("uploadId")
	uploadID := strings.TrimSpace(field.Value())
	if !field.Present() || !field.IsString || uploadID == "" {
		failures.Add("uploadId must be a non-empty string.")
	}
	if err := failures.Err(); err != nil {
		return "", httpx.ValidationError(failures)
	}
	return uploadID, nil
}

func (h *Handler) completeAvatarUpload(w http.ResponseWriter, r *http.Request) {
	uploadID, err := decodeUploadID(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	h.complete(w, r, uploadID)
}

func (h *Handler) completeUpload(w http.ResponseWriter, r *http.Request) {
	uploadID, ok := httpx.RequireUUIDPath(w, r, "id")
	if !ok {
		return
	}
	h.complete(w, r, uploadID)
}

func (h *Handler) complete(w http.ResponseWriter, r *http.Request, uploadID string) {
	ownerID := identity.PrincipalFromRequest(r).Subject
	view, err := h.service.CompleteUpload(r.Context(), ownerID, uploadID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	status := http.StatusOK
	if view.Status == "PROCESSING" {
		status = http.StatusAccepted
	}
	httpx.WriteJSON(w, status, view)
}

func (h *Handler) getUpload(w http.ResponseWriter, r *http.Request) {
	uploadID, ok := httpx.RequireUUIDPath(w, r, "id")
	if !ok {
		return
	}
	ownerID := identity.PrincipalFromRequest(r).Subject
	view, err := h.service.GetUpload(r.Context(), ownerID, uploadID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

func (h *Handler) deleteUpload(w http.ResponseWriter, r *http.Request) {
	uploadID, ok := httpx.RequireUUIDPath(w, r, "id")
	if !ok {
		return
	}
	ownerID := identity.PrincipalFromRequest(r).Subject
	view, err := h.service.DeleteUpload(r.Context(), ownerID, uploadID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, view)
}

func (h *Handler) serveFile(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")
	file, err := h.service.PublicFile(r.Context(), key)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	if !file.Public && !VerifySignedURL(
		key,
		r.URL.Query().Get(signedURLExpiryParam),
		r.URL.Query().Get(signedURLSignatureParam),
		h.service.Config().SigningSecret,
		time.Now(),
	) {
		httpx.WriteError(w, httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "Media not found."))
		return
	}
	storage := h.service.Storage()
	if storage == nil {
		httpx.WriteError(w, httpx.Internal(errors.New("media storage is not configured")))
		return
	}
	objectInfo, err := storage.Stat(r.Context(), file.Key)
	if errors.Is(err, ErrObjectNotFound) {
		httpx.WriteError(w, httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "Media not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, httpx.Internal(fmt.Errorf("stat media file: %w", err)))
		return
	}
	reader, err := storage.Open(r.Context(), file.Key)
	if errors.Is(err, ErrObjectNotFound) {
		httpx.WriteError(w, httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "Media not found."))
		return
	}
	if err != nil {
		httpx.WriteError(w, httpx.Internal(fmt.Errorf("open media file: %w", err)))
		return
	}
	defer func() { _ = reader.Close() }()
	w.Header().Set("Content-Type", file.ContentType)
	w.Header().Set("Content-Length", strconv.FormatInt(objectInfo.Size, 10))
	if file.Public {
		w.Header().Set("Cache-Control", "public, max-age=60")
	} else {
		w.Header().Set("Cache-Control", "private, no-store")
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cross-Origin-Resource-Policy", "cross-origin")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = io.Copy(w, reader)
	}
}
