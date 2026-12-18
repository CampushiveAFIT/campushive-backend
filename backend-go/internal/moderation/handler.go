package moderation

import (
	"net/http"
	"strings"

	"campus-hive/backend-go/internal/httpx"
	"campus-hive/backend-go/internal/identity"
	"campus-hive/backend-go/internal/validate"

	"github.com/go-chi/chi/v5"
)

type Handler struct {
	service *Service
}

func NewHandler(service *Service) *Handler {
	return &Handler{service: service}
}

func (h *Handler) Register(reports, admin chi.Router) {
	reports.Post("/", h.create)
	admin.Get("/reports", h.list)
	admin.Patch("/reports/{id}", h.resolve)
	admin.Post("/users/{id}/suspend", h.suspend)
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request) {
	body, err := httpx.DecodeBody(r, "targetType", "targetId", "reason", "details")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	targetType := body.String("targetType").Transform(validate.Trim)
	targetID := body.String("targetId").Transform(validate.Trim)
	reason := body.String("reason").Transform(validate.Trim)
	details := body.String("details").Optional()
	var errs validate.Errors
	errs.Whitelist(body.Unknown())
	errs.IsString(targetType)
	errs.IsString(targetID)
	errs.IsString(reason)
	errs.MinLength(reason, 3, "")
	errs.MaxLength(reason, 500)
	if details.Present() {
		errs.IsString(details)
		errs.MaxLength(details, 2000)
	}
	if len(errs) > 0 {
		httpx.WriteError(w, httpx.ValidationError(errs))
		return
	}
	var detailsPtr *string
	if details.Present() && !details.IsNull {
		value := details.Value()
		detailsPtr = &value
	}
	report, err := h.service.CreateReport(r.Context(), identity.PrincipalFromRequest(r).Subject,
		strings.ToUpper(targetType.Value()), targetID.Value(), reason.Value(), detailsPtr)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, report)
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	status := strings.ToUpper(r.URL.Query().Get("status"))
	if status != "" && status != "OPEN" && status != "REVIEWED" && status != "ACTIONED" && status != "DISMISSED" {
		httpx.WriteError(w, httpx.ValidationMessage("status must be OPEN, REVIEWED, ACTIONED, or DISMISSED."))
		return
	}
	reports, err := h.service.ListReports(r.Context(), identity.PrincipalFromRequest(r).Subject, status, 100)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": reports})
}

func (h *Handler) resolve(w http.ResponseWriter, r *http.Request) {
	reportID, ok := httpx.RequireUUIDPath(w, r, "id")
	if !ok {
		return
	}
	body, err := httpx.DecodeBody(r, "status", "resolution")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	status := body.String("status").Transform(validate.Trim)
	resolution := body.String("resolution").Transform(validate.Trim)
	var errs validate.Errors
	errs.Whitelist(body.Unknown())
	errs.IsString(status)
	errs.IsString(resolution)
	errs.MinLength(resolution, 3, "")
	errs.MaxLength(resolution, 2000)
	if len(errs) > 0 {
		httpx.WriteError(w, httpx.ValidationError(errs))
		return
	}
	statusValue := strings.ToUpper(status.Value())
	if statusValue != "REVIEWED" && statusValue != "ACTIONED" && statusValue != "DISMISSED" {
		httpx.WriteError(w, httpx.ValidationMessage("status must be REVIEWED, ACTIONED, or DISMISSED."))
		return
	}
	report, err := h.service.ResolveReport(r.Context(), identity.PrincipalFromRequest(r).Subject,
		reportID, statusValue, resolution.Value())
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, report)
}

func (h *Handler) suspend(w http.ResponseWriter, r *http.Request) {
	userID, ok := httpx.RequireUUIDPath(w, r, "id")
	if !ok {
		return
	}
	body, err := httpx.DecodeBody(r, "reason")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	reason := body.String("reason").Transform(validate.Trim)
	var errs validate.Errors
	errs.Whitelist(body.Unknown())
	errs.IsString(reason)
	errs.MinLength(reason, 3, "")
	errs.MaxLength(reason, 2000)
	if len(errs) > 0 {
		httpx.WriteError(w, httpx.ValidationError(errs))
		return
	}
	if err := h.service.SuspendUser(r.Context(), identity.PrincipalFromRequest(r).Subject, userID, reason.Value()); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"suspended": true})
}
