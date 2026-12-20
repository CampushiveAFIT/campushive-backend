package posts

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"campus-hive/backend-go/internal/database"
	"campus-hive/backend-go/internal/httpx"
	"campus-hive/backend-go/internal/identity"
	"campus-hive/backend-go/internal/validate"

	"github.com/go-chi/chi/v5"
)

var postVisibilities = []string{"PUBLIC", "UNIVERSITY", "COMMUNITY", "FOLLOWERS"}

type Handler struct {
	service *Service
}

func NewHandler(db *database.DB, opts ...Option) *Handler {
	return &Handler{service: NewService(db, opts...)}
}

func (h *Handler) Register(posts, comments, users, universities, communities, hashtags chi.Router) {
	posts.Post("/", h.create)
	posts.Get("/{id}", h.detail)
	posts.Patch("/{id}", h.update)
	posts.Delete("/{id}", h.remove)
	posts.Post("/{id}/like", h.like)
	posts.Delete("/{id}/like", h.unlike)
	posts.Post("/{id}/bookmark", h.bookmark)
	posts.Delete("/{id}/bookmark", h.unbookmark)
	posts.Post("/{id}/share", h.share)
	posts.Post("/{id}/comments", h.createComment)
	posts.Get("/{id}/comments", h.listComments)

	comments.Patch("/{id}", h.updateComment)
	comments.Delete("/{id}", h.deleteComment)

	users.Get("/me/bookmarks", h.listBookmarks)
	users.Get("/{id}/posts", h.listByAuthor)
	universities.Get("/{slug}/posts", h.listByUniversity)
	communities.Get("/{id}/posts", h.listByCommunity)

	hashtags.Get("/", h.searchHashtags)
	hashtags.Get("/trending", h.trendingHashtags)
	hashtags.Get("/{name}/posts", h.listByHashtag)
}

func requireUUID(w http.ResponseWriter, r *http.Request, param string) (string, bool) {
	return httpx.RequireUUIDPath(w, r, param)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	body, err := httpx.DecodeBody(r, "content", "visibility", "communityId", "eventId", "media")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	content := body.String("content").Transform(validate.Trim)
	visibility := body.String("visibility").Optional()
	communityID := body.String("communityId").Optional()
	eventID := body.String("eventId").Optional()

	media, mediaErr := ParseMediaInput(body.Raw("media"))
	if mediaErr != nil {
		httpx.WriteError(w, httpx.NewError(http.StatusBadRequest, httpx.CodeValidationError, mediaErr.Error()))
		return
	}

	var errs validate.Errors
	errs.Whitelist(body.Unknown())
	errs.Text(content, 1, 5000, "content must not be empty.")
	errs.Enum(visibility, postVisibilities, "")
	errs.UUID(communityID, 4, "")
	errs.UUID(eventID, 4, "")
	for _, msg := range ValidateMediaInputs(media) {
		errs.Add(msg)
	}
	if err := errs.Err(); err != nil {
		httpx.WriteError(w, httpx.ValidationError(errs))
		return
	}

	req := CreatePostRequest{Content: content.Value(), Media: NormalizeMedia(media)}
	if visibility.Present() && visibility.IsString {
		req.Visibility = visibility.Value()
	}
	if communityID.Present() && communityID.IsString {
		v := communityID.Value()
		req.CommunityID = &v
	}
	if eventID.Present() && eventID.IsString {
		v := eventID.Value()
		req.EventID = &v
	}

	viewerID := identity.PrincipalFromRequest(r).Subject
	post, err := h.service.Create(r.Context(), viewerID, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, post)
}

func (h *Handler) detail(w http.ResponseWriter, r *http.Request) {
	id, ok := requireUUID(w, r, "id")
	if !ok {
		return
	}
	viewerID := identity.PrincipalFromRequest(r).Subject
	post, err := h.service.Detail(r.Context(), viewerID, id)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, post)
}

func (h *Handler) update(w http.ResponseWriter, r *http.Request) {
	id, ok := requireUUID(w, r, "id")
	if !ok {
		return
	}
	body, err := httpx.DecodeBody(r, "content", "visibility", "media")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	content := body.String("content").Transform(validate.Trim).Optional()
	visibility := body.String("visibility").Optional()

	var media []MediaInput
	mediaPresent := false
	if raw := body.Raw("media"); len(raw) > 0 && string(raw) != "null" {
		mediaPresent = true
		media, err = ParseMediaInput(raw)
		if err != nil {
			httpx.WriteError(w, httpx.NewError(http.StatusBadRequest, httpx.CodeValidationError, err.Error()))
			return
		}
	}

	var errs validate.Errors
	errs.Whitelist(body.Unknown())
	errs.Text(content, 1, 5000, "content must not be empty.")
	errs.Enum(visibility, postVisibilities, "")
	for _, msg := range ValidateMediaInputs(media) {
		errs.Add(msg)
	}
	if err := errs.Err(); err != nil {
		httpx.WriteError(w, httpx.ValidationError(errs))
		return
	}

	req := UpdatePostRequest{}
	if content.Present() && content.IsString {
		v := content.Value()
		req.Content = &v
	}
	if visibility.Present() && visibility.IsString {
		v := visibility.Value()
		req.Visibility = &v
	}
	if mediaPresent {
		norm := NormalizeMedia(media)
		req.Media = &norm
	}

	viewerID := identity.PrincipalFromRequest(r).Subject
	post, err := h.service.Update(r.Context(), viewerID, id, req)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, post)
}

func (h *Handler) remove(w http.ResponseWriter, r *http.Request) {
	id, ok := requireUUID(w, r, "id")
	if !ok {
		return
	}
	viewerID := identity.PrincipalFromRequest(r).Subject
	result, err := h.service.Remove(r.Context(), viewerID, id)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) like(w http.ResponseWriter, r *http.Request) {
	id, ok := requireUUID(w, r, "id")
	if !ok {
		return
	}
	viewerID := identity.PrincipalFromRequest(r).Subject
	result, err := h.service.Like(r.Context(), viewerID, id)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) unlike(w http.ResponseWriter, r *http.Request) {
	id, ok := requireUUID(w, r, "id")
	if !ok {
		return
	}
	viewerID := identity.PrincipalFromRequest(r).Subject
	result, err := h.service.Unlike(r.Context(), viewerID, id)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) bookmark(w http.ResponseWriter, r *http.Request) {
	id, ok := requireUUID(w, r, "id")
	if !ok {
		return
	}
	viewerID := identity.PrincipalFromRequest(r).Subject
	result, err := h.service.Bookmark(r.Context(), viewerID, id)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) unbookmark(w http.ResponseWriter, r *http.Request) {
	id, ok := requireUUID(w, r, "id")
	if !ok {
		return
	}
	viewerID := identity.PrincipalFromRequest(r).Subject
	result, err := h.service.Unbookmark(r.Context(), viewerID, id)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) share(w http.ResponseWriter, r *http.Request) {
	id, ok := requireUUID(w, r, "id")
	if !ok {
		return
	}
	body, err := httpx.DecodeBody(r, "content")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	content := body.String("content").Transform(validate.Trim)
	var errs validate.Errors
	errs.Whitelist(body.Unknown())
	errs.TextOnlyMax(content, 5000)
	if err := errs.Err(); err != nil {
		httpx.WriteError(w, httpx.ValidationError(errs))
		return
	}
	viewerID := identity.PrincipalFromRequest(r).Subject
	view, err := h.service.Share(r.Context(), viewerID, id, SharePostRequest{Content: content.Value()})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, view)
}

func (h *Handler) listBookmarks(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	viewerID := identity.PrincipalFromRequest(r).Subject
	result, err := h.service.ListBookmarks(r.Context(), viewerID, page)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) createComment(w http.ResponseWriter, r *http.Request) {
	id, ok := requireUUID(w, r, "id")
	if !ok {
		return
	}
	body, err := httpx.DecodeBody(r, "content")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	content := body.String("content").Transform(validate.Trim)

	var errs validate.Errors
	errs.Whitelist(body.Unknown())
	errs.Text(content, 1, 2000, "content must not be empty.")
	if err := errs.Err(); err != nil {
		httpx.WriteError(w, httpx.ValidationError(errs))
		return
	}

	viewerID := identity.PrincipalFromRequest(r).Subject
	comment, err := h.service.CreateComment(r.Context(), viewerID, id, CreateCommentRequest{Content: content.Value()})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, comment)
}

func (h *Handler) listComments(w http.ResponseWriter, r *http.Request) {
	id, ok := requireUUID(w, r, "id")
	if !ok {
		return
	}
	page, err := httpx.ParsePage(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	viewerID := identity.PrincipalFromRequest(r).Subject
	result, err := h.service.ListComments(r.Context(), viewerID, id, page)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) updateComment(w http.ResponseWriter, r *http.Request) {
	id, ok := requireUUID(w, r, "id")
	if !ok {
		return
	}
	body, err := httpx.DecodeBody(r, "content")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	content := body.String("content").Transform(validate.Trim)

	var errs validate.Errors
	errs.Whitelist(body.Unknown())
	errs.Text(content, 1, 2000, "content must not be empty.")
	if err := errs.Err(); err != nil {
		httpx.WriteError(w, httpx.ValidationError(errs))
		return
	}

	viewerID := identity.PrincipalFromRequest(r).Subject
	comment, err := h.service.UpdateComment(r.Context(), viewerID, id, UpdateCommentRequest{Content: content.Value()})
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, comment)
}

func (h *Handler) deleteComment(w http.ResponseWriter, r *http.Request) {
	id, ok := requireUUID(w, r, "id")
	if !ok {
		return
	}
	viewerID := identity.PrincipalFromRequest(r).Subject
	result, err := h.service.DeleteComment(r.Context(), viewerID, id)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) listByAuthor(w http.ResponseWriter, r *http.Request) {
	id, ok := requireUUID(w, r, "id")
	if !ok {
		return
	}
	page, err := httpx.ParsePage(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	viewerID := identity.PrincipalFromRequest(r).Subject
	result, err := h.service.ListByAuthor(r.Context(), viewerID, id, page)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) listByUniversity(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	page, err := httpx.ParsePage(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	viewerID := identity.PrincipalFromRequest(r).Subject
	result, err := h.service.ListByUniversity(r.Context(), viewerID, slug, page)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) listByCommunity(w http.ResponseWriter, r *http.Request) {
	id, ok := requireUUID(w, r, "id")
	if !ok {
		return
	}
	page, err := httpx.ParsePage(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	viewerID := identity.PrincipalFromRequest(r).Subject
	result, err := h.service.ListByCommunity(r.Context(), viewerID, id, page)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) searchHashtags(w http.ResponseWriter, r *http.Request) {
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 50 {
			httpx.WriteError(w, httpx.NewError(http.StatusBadRequest, httpx.CodeValidationError, "limit must be between 1 and 50."))
			return
		}
		limit = n
	}
	result, err := h.service.SearchHashtags(r.Context(), q, limit)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": result})
}

func (h *Handler) listByHashtag(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	page, err := httpx.ParsePage(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	viewerID := identity.PrincipalFromRequest(r).Subject
	result, err := h.service.ListByHashtag(r.Context(), viewerID, name, page)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) trendingHashtags(w http.ResponseWriter, r *http.Request) {
	limit := 20
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 50 {
			httpx.WriteError(w, httpx.NewError(http.StatusBadRequest, httpx.CodeValidationError, "limit must be between 1 and 50."))
			return
		}
		limit = n
	}
	window := 7 * 24 * time.Hour
	if raw := r.URL.Query().Get("windowDays"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 90 {
			httpx.WriteError(w, httpx.NewError(http.StatusBadRequest, httpx.CodeValidationError, "windowDays must be between 1 and 90."))
			return
		}
		window = time.Duration(n) * 24 * time.Hour
	}
	result, err := h.service.TrendingHashtags(r.Context(), window, limit)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": result})
}
