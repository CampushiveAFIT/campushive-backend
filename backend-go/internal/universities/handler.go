package universities

import (
	"net/http"

	"campus-hive/backend-go/internal/database"
	"campus-hive/backend-go/internal/httpx"
	"campus-hive/backend-go/internal/identity"
	"campus-hive/backend-go/internal/validate"

	"github.com/go-chi/chi/v5"
)

type Handler struct {
	service *Service
}

func NewHandler(db *database.DB) *Handler {
	return &Handler{service: NewService(db)}
}

// Register mounts university and campus-identity routes.
func (h *Handler) Register(universities chi.Router, users chi.Router) {
	universities.Get("/", h.list)
	universities.Get("/{slug}", h.detail)
	universities.Get("/{slug}/communities", h.listCommunities)

	// Campus identity (Bearer required) — mounted on /users.
	users.Get("/me/university", h.myUniversity)
	users.Post("/me/university", h.joinUniversity)
	users.Patch("/me/university", h.joinUniversity) // identical logic

	// Verification personnel endpoints (Bearer required) — mounted on /universities.
	universities.Get("/{slug}/memberships/{userId}", h.getMembership)
	universities.Patch("/{slug}/memberships/{userId}/verify", h.updateVerification)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	page, err := httpx.ParsePage(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	result, err := h.service.List(r.Context(), page)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) detail(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	detail, err := h.service.GetBySlug(r.Context(), slug)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, detail)
}

func (h *Handler) listCommunities(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	page, err := httpx.ParsePage(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	viewerID := identity.PrincipalFromRequest(r).Subject
	result, err := h.service.ListCommunities(r.Context(), slug, viewerID, page)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func (h *Handler) myUniversity(w http.ResponseWriter, r *http.Request) {
	viewerID := identity.PrincipalFromRequest(r).Subject
	m, err := h.service.MyUniversity(r.Context(), viewerID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m)
}

// membershipResponse wraps a membership view with its verification history.
// MatricNumber and VerificationStatus are only populated when the viewer is the
// member themselves or verification personnel for the university.
type membershipResponse struct {
	Membership MembershipView             `json:"membership"`
	History    []VerificationHistoryEntry `json:"history"`
}

func (h *Handler) joinUniversity(w http.ResponseWriter, r *http.Request) {
	body, err := httpx.DecodeBody(r, "universityId", "matricNumber")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	universityID := body.String("universityId")
	matricNumber := body.String("matricNumber").Optional()

	var errs validate.Errors
	errs.Whitelist(body.Unknown())
	errs.UUID(universityID, 4, "universityId must be a valid UUID.")
	errs.TextOnlyMax(matricNumber, 100)
	if err := errs.Err(); err != nil {
		httpx.WriteError(w, httpx.ValidationError(errs))
		return
	}

	var matricNumberPtr *string
	if matricNumber.Present() {
		if !matricNumber.IsNull {
			value := matricNumber.Value()
			matricNumberPtr = &value
		}
	}

	viewerID := identity.PrincipalFromRequest(r).Subject
	m, err := h.service.JoinOrSwitch(r.Context(), viewerID, universityID.Value(), matricNumberPtr)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, m)
}

func (h *Handler) getMembership(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	userID := chi.URLParam(r, "userId")
	viewerID := identity.PrincipalFromRequest(r).Subject

	u, err := h.service.GetBySlug(r.Context(), slug)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	m, history, err := h.service.GetMembershipForViewer(r.Context(), u.UniversityView.ID, userID, viewerID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, membershipResponse{Membership: m, History: history})
}

func (h *Handler) updateVerification(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	userID := chi.URLParam(r, "userId")
	actorID := identity.PrincipalFromRequest(r).Subject

	u, err := h.service.GetBySlug(r.Context(), slug)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	body, err := httpx.DecodeBody(r, "verificationStatus", "reason")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	status := body.String("verificationStatus")
	reason := body.String("reason").Optional()

	var errs validate.Errors
	errs.Whitelist(body.Unknown())
	errs.Enum(status, []string{"UNVERIFIED", "PENDING", "VERIFIED", "REJECTED"},
		"verificationStatus must be one of UNVERIFIED, PENDING, VERIFIED, REJECTED.")
	errs.TextOnlyMax(reason, 1000)
	if err := errs.Err(); err != nil {
		httpx.WriteError(w, httpx.ValidationError(errs))
		return
	}

	var reasonPtr *string
	if reason.Present() && !reason.IsNull {
		value := reason.Value()
		reasonPtr = &value
	}

	m, err := h.service.UpdateVerification(r.Context(), u.UniversityView.ID, userID, status.Value(), actorID, reasonPtr)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, membershipResponse{Membership: m, History: nil})
}
