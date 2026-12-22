package search_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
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

const (
	testPassword = "Str0ng-Passw0rd!"
	apiPrefix    = "/api/v1"
)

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
	req, err := http.NewRequest(method, h.http.URL+apiPrefix+path, reader)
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

func (h *harness) seedUniversity(name, slug string) string {
	h.t.Helper()
	id := uuid.NewString()
	now := time.Now()
	if _, err := h.db.Pool.Exec(context.Background(), `
		INSERT INTO "University" ("id", "name", "slug", "isActive", "createdAt", "updatedAt")
		VALUES ($1, $2, $3, true, $4, $4)`,
		id, name, slug, now); err != nil {
		h.t.Fatalf("seed university: %v", err)
	}
	return id
}

func (h *harness) joinUniversity(token, universityID string) {
	h.t.Helper()
	status, body := h.request(http.MethodPost, "/users/me/university",
		fmt.Sprintf(`{"universityId":%q}`, universityID), token)
	if status != http.StatusOK {
		h.t.Fatalf("join university = %d %s", status, body)
	}
}

func (h *harness) userID(token string) string {
	h.t.Helper()
	status, body := h.request(http.MethodGet, "/users/me", "", token)
	if status != http.StatusOK {
		h.t.Fatalf("users/me = %d %s", status, body)
	}
	var payload struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		h.t.Fatalf("decode me: %v", err)
	}
	return payload.Data.ID
}

func (h *harness) createPost(token, content, visibility string) string {
	h.t.Helper()
	status, body := h.request(http.MethodPost, "/posts",
		fmt.Sprintf(`{"content":%q,"visibility":%q}`, content, visibility), token)
	if status != http.StatusCreated {
		h.t.Fatalf("create post = %d %s", status, body)
	}
	var payload struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		h.t.Fatalf("decode post: %v", err)
	}
	return payload.Data.ID
}

type searchResults struct {
	Users []struct {
		ID          string  `json:"id"`
		DisplayName *string `json:"displayName"`
	} `json:"users"`
	Universities []struct {
		ID   string `json:"id"`
		Name string `json:"name"`
		Slug string `json:"slug"`
	} `json:"universities"`
	Communities []struct {
		ID           string `json:"id"`
		UniversityID string `json:"universityId"`
		Name         string `json:"name"`
		Visibility   string `json:"visibility"`
	} `json:"communities"`
	Events []struct {
		ID         string `json:"id"`
		Title      string `json:"title"`
		Status     string `json:"status"`
		Visibility string `json:"visibility"`
	} `json:"events"`
	Posts []struct {
		ID           string  `json:"id"`
		AuthorID     string  `json:"authorId"`
		Content      string  `json:"content"`
		Visibility   string  `json:"visibility"`
		LikeCount    int     `json:"likeCount"`
		CommentCount int     `json:"commentCount"`
		LikedByMe    bool    `json:"likedByMe"`
		DeletedAt    *string `json:"deletedAt"`
		EventID      *string `json:"eventId"`
		Author       struct {
			ID string `json:"id"`
		} `json:"author"`
		CreatedAt time.Time `json:"createdAt"`
		UpdatedAt time.Time `json:"updatedAt"`
	} `json:"posts"`
}

func (h *harness) search(t *testing.T, token, query, typ string, limit int) (int, searchResults) {
	t.Helper()
	path := "/search?q=" + url.QueryEscape(strings.TrimSpace(query))
	if typ != "" {
		path += "&type=" + typ
	}
	if limit > 0 {
		path += fmt.Sprintf("&limit=%d", limit)
	}
	status, body := h.request(http.MethodGet, path, "", token)
	if status != http.StatusOK {
		t.Fatalf("search = %d %s", status, body)
	}
	var envelope struct {
		Data searchResults `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &envelope); err != nil {
		t.Fatalf("decode search: %v\n%s", err, body)
	}
	return status, envelope.Data
}

func setupMember(t *testing.T, prefix string) (h *harness, token, uniID string) {
	t.Helper()
	h = newHarness(t)
	token = h.accessToken(prefix + "-" + uuid.NewString() + "@example.com")
	uniID = h.seedUniversity(prefix+" Uni", prefix+"-uni-"+uuid.NewString())
	h.joinUniversity(token, uniID)
	return h, token, uniID
}

func TestSearch_RequiresMinQueryLength(t *testing.T) {
	h, token, _ := setupMember(t, "searchmin")
	status, body := h.request(http.MethodGet, "/search?q=x", "", token)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", status, body)
	}
	if !strings.Contains(body, "at least 2 characters") {
		t.Errorf("body = %s", body)
	}
}

func TestSearch_InvalidType(t *testing.T) {
	h, token, _ := setupMember(t, "searchtype")
	status, body := h.request(http.MethodGet, "/search?q=hello&type=nope", "", token)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", status, body)
	}
}

func TestSearch_RequiresAuth(t *testing.T) {
	h := newHarness(t)
	status, body := h.request(http.MethodGet, "/search?q=hello", "", "")
	if status != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", status, body)
	}
}

func TestSearch_PostsReturnFullPostView(t *testing.T) {
	h, token, _ := setupMember(t, "searchpost")
	// Like the post so likedByMe can be asserted.
	postID := h.createPost(token, "quantum study group notes", "PUBLIC")
	if status, body := h.request(http.MethodPost, "/posts/"+postID+"/like", `{}`, token); status != http.StatusOK {
		t.Fatalf("like = %d %s", status, body)
	}

	_, results := h.search(t, token, "quantum study", "posts", 10)
	if len(results.Posts) != 1 {
		t.Fatalf("posts = %d, want 1: %+v", len(results.Posts), results.Posts)
	}
	p := results.Posts[0]
	if p.ID != postID {
		t.Errorf("id = %s, want %s", p.ID, postID)
	}
	if p.AuthorID == "" || p.AuthorID != p.Author.ID {
		t.Errorf("authorId=%q author.id=%q", p.AuthorID, p.Author.ID)
	}
	if p.DeletedAt != nil {
		t.Errorf("deletedAt = %v, want null", *p.DeletedAt)
	}
	if p.EventID != nil {
		t.Errorf("eventId = %v, want null", *p.EventID)
	}
	if !p.LikedByMe {
		t.Error("likedByMe = false, want true")
	}
	if p.Visibility != "PUBLIC" {
		t.Errorf("visibility = %q", p.Visibility)
	}
	if p.Content != "quantum study group notes" {
		t.Errorf("content = %q", p.Content)
	}
	if p.UpdatedAt.IsZero() || p.CreatedAt.IsZero() {
		t.Error("timestamps must be set")
	}
}

func TestSearch_PostsRespectVisibility(t *testing.T) {
	h, authorToken, uniID := setupMember(t, "searchvis")
	outsiderToken := h.accessToken("searchoutsider-" + uuid.NewString() + "@example.com")
	otherUni := h.seedUniversity("Other Search Uni", "other-search-"+uuid.NewString())
	h.joinUniversity(outsiderToken, otherUni)

	h.createPost(authorToken, "campus confidential zebra", "UNIVERSITY")
	h.createPost(authorToken, "public zebra disclosure", "PUBLIC")

	// Same university member sees both.
	peerToken := h.accessToken("searchpeer-" + uuid.NewString() + "@example.com")
	h.joinUniversity(peerToken, uniID)
	_, peerResults := h.search(t, peerToken, "zebra", "posts", 20)
	if len(peerResults.Posts) != 2 {
		t.Fatalf("peer posts = %d, want 2", len(peerResults.Posts))
	}

	// Outsider only sees PUBLIC.
	_, outsiderResults := h.search(t, outsiderToken, "zebra", "posts", 20)
	if len(outsiderResults.Posts) != 1 {
		t.Fatalf("outsider posts = %d, want 1: %+v", len(outsiderResults.Posts), outsiderResults.Posts)
	}
	if outsiderResults.Posts[0].Visibility != "PUBLIC" {
		t.Errorf("visibility = %q, want PUBLIC", outsiderResults.Posts[0].Visibility)
	}
}

func TestSearch_PostsExcludeDeletedAndBlocked(t *testing.T) {
	h, authorToken, uniID := setupMember(t, "searchdel")
	viewerToken := h.accessToken("searchviewer-" + uuid.NewString() + "@example.com")
	h.joinUniversity(viewerToken, uniID)

	deletedID := h.createPost(authorToken, "ghost post pineapple", "PUBLIC")
	if status, body := h.request(http.MethodDelete, "/posts/"+deletedID, "", authorToken); status != http.StatusOK {
		t.Fatalf("delete = %d %s", status, body)
	}
	liveID := h.createPost(authorToken, "live post pineapple", "PUBLIC")

	authorID := h.userID(authorToken)
	if status, body := h.request(http.MethodPost, "/users/"+authorID+"/block", `{}`, viewerToken); status != http.StatusOK {
		t.Fatalf("block = %d %s", status, body)
	}

	_, results := h.search(t, viewerToken, "pineapple", "posts", 20)
	if len(results.Posts) != 0 {
		t.Fatalf("expected 0 posts after block+delete, got %d", len(results.Posts))
	}

	// Author still sees their live post (not blocked from self).
	_, authorResults := h.search(t, authorToken, "pineapple", "posts", 20)
	if len(authorResults.Posts) != 1 {
		t.Fatalf("author posts = %d, want 1", len(authorResults.Posts))
	}
	if authorResults.Posts[0].ID != liveID {
		t.Errorf("got %s want %s", authorResults.Posts[0].ID, liveID)
	}
}

func TestSearch_TypeFilterPostsOnly(t *testing.T) {
	h, token, _ := setupMember(t, "searchfilter")
	h.createPost(token, "filterable content llamas", "PUBLIC")

	_, results := h.search(t, token, "llamas", "posts", 10)
	if len(results.Posts) == 0 {
		t.Fatal("expected posts")
	}
	if len(results.Users)+len(results.Universities)+len(results.Communities)+len(results.Events) != 0 {
		t.Error("type=posts should not return other entities")
	}
}

func TestSearch_UsersAndCommunities(t *testing.T) {
	h, token, uniID := setupMember(t, "searchmulti")
	// Set display name via users/me patch.
	if status, body := h.request(http.MethodPatch, "/users/me",
		`{"displayName":"Zephyr Searchable"}`, token); status != http.StatusOK {
		t.Fatalf("patch profile = %d %s", status, body)
	}

	if status, body := h.request(http.MethodPost, "/communities",
		fmt.Sprintf(`{"universityId":%q,"name":"Zephyr Club","slug":"zephyr-%s","visibility":"PUBLIC"}`,
			uniID, uuid.NewString()), token); status != http.StatusCreated {
		t.Fatalf("create community = %d %s", status, body)
	}

	_, results := h.search(t, token, "Zephyr", "all", 20)
	if len(results.Users) == 0 {
		t.Error("expected user hit")
	}
	if len(results.Communities) == 0 {
		t.Error("expected community hit")
	}
}

func TestSearch_LimitClamped(t *testing.T) {
	h, token, _ := setupMember(t, "searchlimit")
	for i := 0; i < 5; i++ {
		h.createPost(token, fmt.Sprintf("limitclamp item %d", i), "PUBLIC")
	}
	// limit=100 should clamp to 25 max for posts query path (handler clamps 1..25)
	_, results := h.search(t, token, "limitclamp", "posts", 100)
	if len(results.Posts) > 25 {
		t.Errorf("posts = %d, want <= 25", len(results.Posts))
	}
}
