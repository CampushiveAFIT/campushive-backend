package events_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"campus-hive/backend-go/internal/database"
	"campus-hive/backend-go/internal/httpserver"
	"campus-hive/backend-go/internal/ratelimit"
	"campus-hive/backend-go/internal/routes"
	"campus-hive/backend-go/internal/testutil"

	"github.com/google/uuid"
)

const testPassword = "Str0ng-Passw0rd!"

type harness struct {
	t    *testing.T
	http *httptest.Server
	db   *database.DB
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	redisClient := testutil.StartRedis(t)
	logger := testutil.TestLogger(t)
	server := httpserver.New(httpserver.Options{
		Config:         testutil.TestConfig(t),
		Logger:         logger,
		DB:             db,
		Redis:          redisClient,
		Limiter:        ratelimit.New(redisClient.Redis(), logger),
		RegisterRoutes: routes.Register,
	})
	httpServer := httptest.NewServer(server.Router())
	t.Cleanup(httpServer.Close)
	return &harness{t: t, http: httpServer, db: db}
}

func (h *harness) request(method, path, body, token string) (int, string) {
	h.t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, h.http.URL+"/api/v1"+path, reader)
	if err != nil {
		h.t.Fatalf("build request: %v", err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := h.http.Client().Do(req)
	if err != nil {
		h.t.Fatalf("%s %s: %v", method, path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(raw)
}

func (h *harness) accessToken(email string) string {
	h.t.Helper()
	status, body := h.request(http.MethodPost, "/auth/register",
		fmt.Sprintf(`{"email":%q,"password":%q}`, email, testPassword), "")
	if status != http.StatusCreated {
		h.t.Fatalf("register = %d %s", status, body)
	}
	status, body = h.request(http.MethodPost, "/auth/login",
		fmt.Sprintf(`{"email":%q,"password":%q}`, email, testPassword), "")
	if status != http.StatusOK {
		h.t.Fatalf("login = %d %s", status, body)
	}
	var payload struct {
		Data struct {
			AccessToken string `json:"accessToken"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		h.t.Fatalf("decode login: %v", err)
	}
	return payload.Data.AccessToken
}

func (h *harness) seedUniversity(name, slug string, isActive bool) string {
	h.t.Helper()
	id := uuid.NewString()
	now := time.Now()
	if _, err := 	h.db.Pool.Exec(context.Background(), `
		INSERT INTO "University" ("id", "name", "slug", "isActive", "createdAt", "updatedAt")
		VALUES ($1, $2, $3, $4, $5, $5)`,
		id, name, slug, isActive, now); err != nil {
		h.t.Fatalf("seed university %s: %v", slug, err)
	}
	return id
}

func (h *harness) joinUniversity(token, universityID string) {
	h.t.Helper()
	status, body := h.request(http.MethodPost, "/users/me/university",
		fmt.Sprintf(`{"universityId":%q}`, universityID), token)
	if status != http.StatusOK {
		h.t.Fatalf("join uni = %d %s", status, body)
	}
}

func TestCreateEvent_Valid(t *testing.T) {
	h := newHarness(t)
	email := "org-" + uuid.NewString() + "@example.com"
	token := h.accessToken(email)
	uniID := h.seedUniversity("Event Uni", "event-uni-"+uuid.NewString(), true)
	h.joinUniversity(token, uniID)

	starts := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	body := fmt.Sprintf(`{"title":"Test Event","type":"SOCIAL","startsAt":%q,"capacity":10,"visibility":"UNIVERSITY"}`, starts)
	status, resp := h.request(http.MethodPost, "/events", body, token)
	if status != http.StatusCreated {
		t.Fatalf("create = %d %s", status, resp)
	}
	var payload struct {
		Data struct {
			ID    string `json:"id"`
			Title string `json:"title"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(resp), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if payload.Data.ID == "" || payload.Data.Title != "Test Event" {
		t.Fatalf("bad response: %s", resp)
	}
}

func TestTicket_Claim_Success(t *testing.T) {
	h := newHarness(t)
	email := "claimer-" + uuid.NewString() + "@example.com"
	token := h.accessToken(email)
	uniID := h.seedUniversity("Ticket Uni", "ticket-uni-"+uuid.NewString(), true)
	h.joinUniversity(token, uniID)

	starts := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	body := fmt.Sprintf(`{"title":"Ticket Event","type":"SOCIAL","startsAt":%q,"capacity":5,"visibility":"UNIVERSITY"}`, starts)
	status, resp := h.request(http.MethodPost, "/events", body, token)
	if status != http.StatusCreated {
		t.Fatalf("create event = %d %s", status, resp)
	}
	var ev struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(resp), &ev); err != nil {
		t.Fatalf("decode event: %v", err)
	}
	eventID := ev.Data.ID

	// Publish the event so registration is open.
	status, resp = h.request(http.MethodPatch, "/events/"+eventID, `{"status":"PUBLISHED"}`, token)
	if status != http.StatusOK {
		t.Fatalf("publish = %d %s", status, resp)
	}

	status, resp = h.request(http.MethodPost, "/events/"+eventID+"/register", "", token)
	if status != http.StatusCreated {
		t.Fatalf("claim = %d %s", status, resp)
	}
}
func TestTicket_Duplicate_Claim(t *testing.T) {
	h := newHarness(t)
	email := "dup-" + uuid.NewString() + "@example.com"
	token := h.accessToken(email)
	uniID := h.seedUniversity("Dup Uni", "dup-uni-"+uuid.NewString(), true)
	h.joinUniversity(token, uniID)

	starts := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	body := fmt.Sprintf(`{"title":"Dup Event","type":"SOCIAL","startsAt":%q,"capacity":5,"visibility":"UNIVERSITY"}`, starts)
	status, resp := h.request(http.MethodPost, "/events", body, token)
	if status != http.StatusCreated {
		t.Fatalf("create event = %d %s", status, resp)
	}
	var ev struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	json.Unmarshal([]byte(resp), &ev)
	eventID := ev.Data.ID
	h.request(http.MethodPatch, "/events/"+eventID, `{"status":"PUBLISHED"}`, token)

	// first claim
	status, _ = h.request(http.MethodPost, "/events/"+eventID+"/register", "", token)
	if status != http.StatusCreated {
		t.Fatalf("first claim = %d", status)
	}
	// second claim
	status, resp = h.request(http.MethodPost, "/events/"+eventID+"/register", "", token)
	if status != http.StatusOK {
		t.Fatalf("second claim = %d %s", status, resp)
	}
}

func TestCreateEvent_InvalidMissingTitle(t *testing.T) {
	h := newHarness(t)
	email := "org2-" + uuid.NewString() + "@example.com"
	token := h.accessToken(email)
	uniID := h.seedUniversity("Event Uni2", "event-uni2-"+uuid.NewString(), true)
	h.joinUniversity(token, uniID)

	starts := time.Now().Add(24 * time.Hour).UTC().Format(time.RFC3339)
	body := fmt.Sprintf(`{"type":"SOCIAL","startsAt":%q,"capacity":10,"visibility":"UNIVERSITY"}`, starts)
	status, resp := h.request(http.MethodPost, "/events", body, token)
	if status != http.StatusBadRequest {
		t.Fatalf("create = %d, want 400: %s", status, resp)
	}
}
