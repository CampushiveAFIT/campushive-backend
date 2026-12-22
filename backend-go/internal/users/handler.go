package users

import (
	"net/http"
	"regexp"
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

func (h *Handler) Register(users chi.Router) {
	users.Get("/me", h.me)
	users.Patch("/me", h.updateMe)
	users.Get("/{id}", h.publicUser)
	users.Get("/me/sessions", h.listSessions)
	users.Delete("/me/sessions/{sessionId}", h.revokeSession)
	users.Get("/me/preferences", h.getPreferences)
	users.Patch("/me/preferences", h.updatePreferences)
	users.Post("/me/deactivate", h.deactivateAccount)
}

func (h *Handler) me(w http.ResponseWriter, r *http.Request) {
	user, err := h.service.Me(r.Context(), identity.PrincipalFromRequest(r).Subject)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, user)
}

func (h *Handler) updateMe(w http.ResponseWriter, r *http.Request) {
	update, err := DecodeProfileUpdate(r)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	user, err := h.service.UpdateProfile(r.Context(), identity.PrincipalFromRequest(r).Subject, update)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, user)
}

func (h *Handler) publicUser(w http.ResponseWriter, r *http.Request) {
	userID, ok := httpx.RequireUUIDPath(w, r, "id")
	if !ok {
		return
	}
	viewerID := ""
	if p, ok := identity.PrincipalFrom(r.Context()); ok {
		viewerID = p.Subject
	}
	profile, err := h.service.GetProfileForViewer(r.Context(), userID, viewerID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, profile)
}

func (h *Handler) listSessions(w http.ResponseWriter, r *http.Request) {
	viewerID := identity.PrincipalFromRequest(r).Subject
	sessions, err := h.service.ListSessions(r.Context(), viewerID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, sessions)
}

func (h *Handler) revokeSession(w http.ResponseWriter, r *http.Request) {
	sessionID, ok := httpx.RequireUUIDPath(w, r, "sessionId")
	if !ok {
		return
	}
	viewerID := identity.PrincipalFromRequest(r).Subject
	if err := h.service.RevokeSession(r.Context(), viewerID, sessionID); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"revoked": true})
}

func (h *Handler) getPreferences(w http.ResponseWriter, r *http.Request) {
	viewerID := identity.PrincipalFromRequest(r).Subject
	prefs, err := h.service.GetPreferences(r.Context(), viewerID)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, prefs)
}

func (h *Handler) updatePreferences(w http.ResponseWriter, r *http.Request) {
	viewerID := identity.PrincipalFromRequest(r).Subject
	body, err := httpx.DecodeBody(r, "profileVisibility", "messagingPrivacy", "followPrivacy", "emailDigestEnabled", "marketingEmailsEnabled")
	if err != nil {
		httpx.WriteError(w, err)
		return
	}

	prefs := UserPreferenceView{
		UserID:            viewerID,
		ProfileVisibility: body.String("profileVisibility").Value(),
		MessagingPrivacy:  body.String("messagingPrivacy").Value(),
		FollowPrivacy:     body.String("followPrivacy").Value(),
	}
	if body.String("emailDigestEnabled").Present() {
		prefs.EmailDigestEnabled = body.String("emailDigestEnabled").Value() == "true"
	}
	if body.String("marketingEmailsEnabled").Present() {
		prefs.MarketingEmailsEnabled = body.String("marketingEmailsEnabled").Value() == "true"
	}

	updated, err := h.service.UpdatePreferences(r.Context(), viewerID, prefs)
	if err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, updated)
}

func (h *Handler) deactivateAccount(w http.ResponseWriter, r *http.Request) {
	viewerID := identity.PrincipalFromRequest(r).Subject
	if err := h.service.DeactivateAccount(r.Context(), viewerID); err != nil {
		httpx.WriteError(w, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]bool{"deactivated": true})
}

// UpdateValue is one property of a profile update.
type UpdateValue struct {
	Present bool
	Null    bool
	Text    string
}

func (v UpdateValue) pointer() *string {
	if v.Null {
		return nil
	}
	text := v.Text
	return &text
}

// ProfileUpdate is the profile update request DTO.
type ProfileUpdate struct {
	DisplayName      UpdateValue
	Bio              UpdateValue
	AvatarURL        UpdateValue
	AvatarMediaID    UpdateValue
	Username         UpdateValue
	MessagingPrivacy UpdateValue
}

func (u ProfileUpdate) empty() bool {
	return !u.DisplayName.Present && !u.Bio.Present && !u.AvatarURL.Present && !u.AvatarMediaID.Present && !u.Username.Present && !u.MessagingPrivacy.Present
}

// reservedUsernames are handles that cannot be claimed by any user.
var reservedUsernames = map[string]bool{
	"admin": true, "api": true, "me": true, "root": true, "system": true,
	"support": true, "verify": true, "login": true, "logout": true,
	"register": true, "settings": true, "profile": true, "search": true,
	"universities": true, "communities": true, "posts": true,
	"conversations": true, "messages": true, "notifications": true,
	"feed": true, "events": true, "tickets": true, "auth": true,
	"healthz": true, "docs": true,
}

// usernamePattern matches lowercase alphanumeric plus underscore or dash,
// 3 to 30 characters.
var usernamePattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9_-]{1,28}[a-z0-9])?$`)

func DecodeProfileUpdate(r *http.Request) (ProfileUpdate, error) {
	body, err := httpx.DecodeBody(r, "displayName", "bio", "avatarUrl", "avatarMediaId", "username", "messagingPrivacy")
	if err != nil {
		return ProfileUpdate{}, err
	}
	displayName := body.String("displayName").Transform(validate.Trim).Optional()
	bio := body.String("bio").Optional()
	avatarURL := body.String("avatarUrl").Optional()
	avatarMediaID := body.String("avatarMediaId").Optional()
	username := body.String("username").Optional()
	messagingPrivacy := body.String("messagingPrivacy").Transform(func(value string) string {
		return strings.ToUpper(strings.TrimSpace(value))
	}).Optional()

	var errors validate.Errors
	errors.Whitelist(body.Unknown())
	errors.MaxLength(displayName, 120)
	errors.IsString(displayName)
	errors.MaxLength(bio, 500)
	errors.IsString(bio)
	errors.MaxLength(avatarURL, 2048)
	errors.URL(avatarURL)
	errors.IsString(avatarMediaID)
	errors.UUID(avatarMediaID, 0, "")
	if avatarURL.Present() && avatarMediaID.Present() {
		errors.Add("avatarUrl and avatarMediaId may not be combined")
	}
	if messagingPrivacy.Present() && !messagingPrivacy.IsNull {
		switch MessagingPrivacy(strings.ToUpper(strings.TrimSpace(messagingPrivacy.Value()))) {
		case MessagingPrivacyAnyone, MessagingPrivacyFollowers, MessagingPrivacyUniversity:
		default:
			errors.Add("messagingPrivacy must be ANYONE, FOLLOWERS, or UNIVERSITY")
		}
	}
	if messagingPrivacy.IsNull {
		errors.Add("messagingPrivacy may not be null")
	}
	if len(errors) > 0 {
		return ProfileUpdate{}, httpx.ValidationError(errors)
	}

	return ProfileUpdate{
		DisplayName:      updateValue(displayName),
		Bio:              updateValue(bio),
		AvatarURL:        updateValue(avatarURL),
		AvatarMediaID:    updateValue(avatarMediaID),
		Username:         updateValue(username),
		MessagingPrivacy: updateValue(messagingPrivacy),
	}, nil
}

func updateValue(field validate.Field) UpdateValue {
	return UpdateValue{Present: field.Present(), Null: field.IsNull, Text: field.Value()}
}

func nullableTrim(raw string) *string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	return &trimmed
}

func joinComma(values []string) string {
	out := ""
	for i, value := range values {
		if i > 0 {
			out += ", "
		}
		out += value
	}
	return out
}
