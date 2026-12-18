package feed_test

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

func (h *harness) getUserID(email string) string {
	h.t.Helper()
	var id string
	if err := h.db.Pool.QueryRow(context.Background(),
		`SELECT "id" FROM "User" WHERE "email" = $1`, email).Scan(&id); err != nil {
		h.t.Fatalf("get user id for %s: %v", email, err)
	}
	return id
}

func (h *harness) seedUniversity(name, slug string, isActive bool) string {
	h.t.Helper()
	id := uuid.NewString()
	now := time.Now()
	if _, err := h.db.Pool.Exec(context.Background(), `
		INSERT INTO "University" ("id", "name", "slug", "isActive", "createdAt", "updatedAt")
		VALUES ($1, $2, $3, $4, $5, $5)`,
		id, name, slug, isActive, now); err != nil {
		h.t.Fatalf("seed university: %v", err)
	}
	return id
}

func (h *harness) joinUniversity(token, universityID string) int {
	h.t.Helper()
	status, body := h.request(http.MethodPost, "/users/me/university",
		fmt.Sprintf(`{"universityId":%q}`, universityID), token)
	if status != http.StatusOK {
		h.t.Logf("joinUniversity = %d %s", status, body)
	}
	return status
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

type feedItem struct {
	Type      string          `json:"type"`
	ID        string          `json:"id"`
	CreatedAt time.Time       `json:"createdAt"`
	Score     float64         `json:"score"`
	Post      json.RawMessage `json:"post"`
	Event     json.RawMessage `json:"event"`
}

type feedPage struct {
	Items      []feedItem `json:"items"`
	NextCursor *string    `json:"nextCursor"`
}

func (h *harness) getFeed(path, token string) (int, feedPage) {
	h.t.Helper()
	status, body := h.request(http.MethodGet, path, "", token)
	if status != http.StatusOK {
		h.t.Fatalf("feed %s = %d %s", path, status, body)
	}
	var envelope struct {
		Data feedPage `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &envelope); err != nil {
		h.t.Fatalf("decode feed: %v\n%s", err, body)
	}
	return status, envelope.Data
}

func setupMember(t *testing.T, prefix string) (h *harness, token, uniID string) {
	t.Helper()
	h = newHarness(t)
	token = h.accessToken(prefix + "-" + uuid.NewString() + "@example.com")
	uniID = h.seedUniversity(prefix+" Uni", prefix+"-uni-"+uuid.NewString(), true)
	if st := h.joinUniversity(token, uniID); st != http.StatusOK {
		t.Fatalf("join university = %d", st)
	}
	return h, token, uniID
}

func TestFeedHome_RequiresAuth(t *testing.T) {
	h := newHarness(t)
	status, body := h.request(http.MethodGet, "/feed/home", "", "")
	if status != http.StatusUnauthorized {
		t.Fatalf("status = %d, want 401: %s", status, body)
	}
}

func TestFeedHome_ReturnsFeedItemsWithPostShape(t *testing.T) {
	h, token, _ := setupMember(t, "feedhome")
	h.createPost(token, "hello campus alpha", "PUBLIC")

	_, page := h.getFeed("/feed/home?limit=20", token)
	if len(page.Items) == 0 {
		t.Fatal("expected at least one feed item")
	}

	var found bool
	for _, item := range page.Items {
		if item.Type != "POST" && item.Type != "EVENT" {
			t.Errorf("unexpected item type %q", item.Type)
		}
		if item.ID == "" {
			t.Error("item id empty")
		}
		if item.Type == "POST" {
			found = true
			if len(item.Post) == 0 {
				t.Fatal("POST item missing post payload")
			}
			var post struct {
				ID        string  `json:"id"`
				AuthorID  string  `json:"authorId"`
				Content   string  `json:"content"`
				DeletedAt *string `json:"deletedAt"`
				EventID   *string `json:"eventId"`
				LikeCount int     `json:"likeCount"`
				LikedByMe bool    `json:"likedByMe"`
				Author    struct {
					ID string `json:"id"`
				} `json:"author"`
			}
			if err := json.Unmarshal(item.Post, &post); err != nil {
				t.Fatalf("decode post: %v", err)
			}
			if post.AuthorID == "" || post.AuthorID != post.Author.ID {
				t.Errorf("authorId=%q author.id=%q, want equal non-empty", post.AuthorID, post.Author.ID)
			}
			if post.DeletedAt != nil {
				t.Errorf("deletedAt = %v, want null in feed", *post.DeletedAt)
			}
			if post.Content != "hello campus alpha" {
				t.Errorf("content = %q", post.Content)
			}
			if post.EventID != nil {
				t.Errorf("eventId = %v, want null", *post.EventID)
			}
		}
	}
	if !found {
		t.Error("expected a POST item in home feed")
	}
}

func TestFeedHome_HidesDeletedPosts(t *testing.T) {
	h, token, _ := setupMember(t, "feeddel")
	postID := h.createPost(token, "to be deleted soon", "PUBLIC")
	status, body := h.request(http.MethodDelete, "/posts/"+postID, "", token)
	if status != http.StatusOK {
		t.Fatalf("delete = %d %s", status, body)
	}

	_, page := h.getFeed("/feed/home?limit=50", token)
	for _, item := range page.Items {
		if item.Type == "POST" && item.ID == postID {
			t.Fatal("deleted post still present in feed")
		}
	}
}

func TestFeedExplore_OnlyPublicPosts(t *testing.T) {
	h, tokenA, uniA := setupMember(t, "exploreA")
	tokenB := h.accessToken("exploreB-" + uuid.NewString() + "@example.com")
	uniB := h.seedUniversity("Explore B", "explore-b-"+uuid.NewString(), true)
	if st := h.joinUniversity(tokenB, uniB); st != http.StatusOK {
		t.Fatalf("join B = %d", st)
	}

	h.createPost(tokenA, "public from A uniqueexplore", "PUBLIC")
	h.createPost(tokenA, "campus only from A", "UNIVERSITY")
	h.createPost(tokenB, "public from B uniqueexplore", "PUBLIC")
	h.createPost(tokenB, "campus only from B", "UNIVERSITY")

	_, page := h.getFeed("/feed/explore?limit=50", tokenA)
	publicCount := 0
	for _, item := range page.Items {
		if item.Type != "POST" {
			continue
		}
		var post struct {
			Content    string `json:"content"`
			Visibility string `json:"visibility"`
		}
		if err := json.Unmarshal(item.Post, &post); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if post.Visibility != "PUBLIC" {
			t.Errorf("explore returned non-public post %q (%s)", post.Content, post.Visibility)
		}
		if strings.Contains(post.Content, "uniqueexplore") {
			publicCount++
		}
	}
	if publicCount < 2 {
		t.Errorf("expected both public posts, got %d", publicCount)
	}
	_ = uniA
}

func TestFeedUniversity_RequiresMembership(t *testing.T) {
	h, token, uniID := setupMember(t, "feeduni")
	outsider := h.accessToken("outsider-" + uuid.NewString() + "@example.com")

	h.createPost(token, "member campus post", "UNIVERSITY")

	status, body := h.request(http.MethodGet, "/feed/university?limit=20", "", outsider)
	if status != http.StatusForbidden {
		t.Fatalf("outsider status = %d, want 403: %s", status, body)
	}

	_, page := h.getFeed("/feed/university?universityId="+uniID+"&limit=20", token)
	if len(page.Items) == 0 {
		t.Fatal("member expected feed items")
	}
}

func TestFeedUniversity_UnknownUniversity(t *testing.T) {
	h, token, _ := setupMember(t, "feeduni404")
	status, body := h.request(http.MethodGet, "/feed/university?universityId="+uuid.NewString(), "", token)
	if status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404: %s", status, body)
	}
}

func TestFeedCommunity_PrivateRequiresMembership(t *testing.T) {
	h, ownerToken, uniID := setupMember(t, "feedcom")
	memberEmail := "comfeed-" + uuid.NewString() + "@example.com"
	memberToken := h.accessToken(memberEmail)
	h.joinUniversity(memberToken, uniID)
	strangerToken := h.accessToken("strangerfeed-" + uuid.NewString() + "@example.com")
	h.joinUniversity(strangerToken, uniID)

	status, body := h.request(http.MethodPost, "/communities",
		fmt.Sprintf(`{"universityId":%q,"name":"Secret","slug":"secret-%s","visibility":"PRIVATE"}`,
			uniID, uuid.NewString()), ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("create community = %d %s", status, body)
	}
	var comPayload struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &comPayload); err != nil {
		t.Fatalf("decode community: %v", err)
	}
	comID := comPayload.Data.ID

	// Owner is auto-enrolled on create. PRIVATE join is invite-only, so seed
	// the member row directly (as an invite would).
	memberID := h.getUserID(memberEmail)
	now := time.Now()
	if _, err := h.db.Pool.Exec(context.Background(), `
		INSERT INTO "CommunityMembership" ("id","userId","communityId","role","status","createdAt","updatedAt")
		VALUES ($1,$2,$3,'MEMBER','ACTIVE',$4,$4)
		ON CONFLICT DO NOTHING`,
		uuid.NewString(), memberID, comID, now); err != nil {
		t.Fatalf("seed member: %v", err)
	}

	status, body = h.request(http.MethodPost, "/posts",
		fmt.Sprintf(`{"content":"secret chatter","visibility":"COMMUNITY","communityId":%q}`, comID),
		ownerToken)
	if status != http.StatusCreated {
		t.Fatalf("community post = %d %s", status, body)
	}

	// Stranger: forbidden.
	status, body = h.request(http.MethodGet, "/feed/community/"+comID+"?limit=20", "", strangerToken)
	if status != http.StatusForbidden {
		t.Fatalf("stranger status = %d, want 403: %s", status, body)
	}

	// Member sees it.
	_, page := h.getFeed("/feed/community/"+comID+"?limit=20", memberToken)
	if len(page.Items) == 0 {
		t.Fatal("member expected community feed items")
	}
}

func TestFeedCommunity_UnknownID(t *testing.T) {
	h, token, _ := setupMember(t, "feedcom404")
	status, body := h.request(http.MethodGet, "/feed/community/"+uuid.NewString(), "", token)
	if status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404: %s", status, body)
	}
}

func TestFeed_CursorPaginationIsStable(t *testing.T) {
	h, token, _ := setupMember(t, "feedcursor")
	for i := 0; i < 5; i++ {
		h.createPost(token, fmt.Sprintf("cursor post %d", i), "PUBLIC")
	}

	_, page1 := h.getFeed("/feed/explore?limit=2", token)
	if len(page1.Items) != 2 {
		t.Fatalf("page1 items = %d, want 2", len(page1.Items))
	}
	if page1.NextCursor == nil || *page1.NextCursor == "" {
		t.Fatal("expected nextCursor on partial page")
	}

	_, page2 := h.getFeed("/feed/explore?limit=2&cursor="+*page1.NextCursor, token)
	if len(page2.Items) == 0 {
		t.Fatal("page2 empty")
	}
	seen := map[string]bool{}
	for _, it := range page1.Items {
		seen[it.ID] = true
	}
	for _, it := range page2.Items {
		if seen[it.ID] {
			t.Errorf("cursor page repeated item %s", it.ID)
		}
	}
}

func TestFeed_InvalidCursor(t *testing.T) {
	h, token, _ := setupMember(t, "feedbadcursor")
	status, body := h.request(http.MethodGet, "/feed/home?cursor=!!!not-base64!!!", "", token)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", status, body)
	}
}

func TestFeed_LimitValidation(t *testing.T) {
	h, token, _ := setupMember(t, "feedlimit")
	status, body := h.request(http.MethodGet, "/feed/home?limit=0", "", token)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", status, body)
	}
	status, body = h.request(http.MethodGet, "/feed/home?limit=51", "", token)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", status, body)
	}
}

func TestFeedHome_HidesBlockedAuthors(t *testing.T) {
	h, authorToken, uniID := setupMember(t, "feedblockauthor")
	viewerToken := h.accessToken("feedviewer-" + uuid.NewString() + "@example.com")
	h.joinUniversity(viewerToken, uniID)

	authorID := h.userID(authorToken)
	h.createPost(authorToken, "blocked author content uniqueblock", "PUBLIC")

	if status, body := h.request(http.MethodPost, "/users/"+authorID+"/block", `{}`, viewerToken); status != http.StatusOK {
		t.Fatalf("block = %d %s", status, body)
	}

	_, page := h.getFeed("/feed/home?limit=50", viewerToken)
	for _, item := range page.Items {
		if item.Type != "POST" {
			continue
		}
		var post struct {
			AuthorID string `json:"authorId"`
			Content  string `json:"content"`
		}
		if err := json.Unmarshal(item.Post, &post); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if post.AuthorID == authorID {
			t.Errorf("blocked author post still visible: %q", post.Content)
		}
	}
}

func TestFeed_MixedTypesWhenEventsExist(t *testing.T) {
	h, token, uniID := setupMember(t, "feedmix")
	userID := h.userID(token)
	now := time.Now()
	eventID := uuid.NewString()
	if _, err := h.db.Pool.Exec(context.Background(), `
		INSERT INTO "Event" ("id","organizerId","universityId","title","startsAt","capacity","visibility","status","updatedAt")
		VALUES ($1,$2,$3,$4,$5,10,'UNIVERSITY','PUBLISHED',$5)`,
		eventID, userID, uniID, "Mix Event", now.Add(24*time.Hour)); err != nil {
		t.Fatalf("seed event: %v", err)
	}
	h.createPost(token, "post beside event", "PUBLIC")

	_, page := h.getFeed("/feed/university?limit=20", token)
	types := map[string]int{}
	for _, item := range page.Items {
		types[item.Type]++
		if item.Type == "EVENT" {
			if len(item.Event) == 0 {
				t.Error("EVENT item missing event payload")
			}
			if len(item.Post) != 0 {
				t.Error("EVENT item should not embed post")
			}
		}
		if item.Type == "POST" {
			if len(item.Post) == 0 {
				t.Error("POST item missing post payload")
			}
			if len(item.Event) != 0 {
				t.Error("POST item should not embed event at feed top level")
			}
		}
	}
	if types["POST"] == 0 {
		t.Error("expected POST items")
	}
	if types["EVENT"] == 0 {
		t.Error("expected EVENT items")
	}
}

func TestTrendingFeed_PublicPostsRankedByEngagement(t *testing.T) {
	h, token, _ := setupMember(t, "trendfeed")
	id := h.createPost(token, "fresh trending candidate", "PUBLIC")
	h.createPost(token, "secret trending", "FOLLOWERS")

	_, page := h.getFeed("/feed/trending?limit=50", token)
	var found bool
	for _, item := range page.Items {
		if item.Type != "POST" {
			t.Errorf("unexpected item type %q", item.Type)
		}
		if len(item.Post) == 0 {
			continue
		}
		var post struct {
			ID      string `json:"id"`
			Content string `json:"content"`
		}
		if err := json.Unmarshal(item.Post, &post); err != nil {
			t.Fatalf("decode post: %v", err)
		}
		if post.Content == "secret trending" {
			t.Error("private post leaked into trending")
		}
		if post.ID == id {
			found = true
			if item.Score <= 0 {
				t.Errorf("score = %v, want > 0", item.Score)
			}
		}
	}
	if !found {
		t.Fatalf("public post %s missing from trending", id)
	}
}

func TestTrendingFeed_RequiresAuthAndValidLimit(t *testing.T) {
	h, _, _ := setupMember(t, "trendauth")
	status, body := h.request(http.MethodGet, "/feed/trending", "", "")
	if status != http.StatusUnauthorized {
		t.Errorf("no auth = %d, want 401: %s", status, body)
	}
	token := h.accessToken("trendlimit-" + uuid.NewString() + "@example.com")
	// getFeed fatals on non-200, so use raw request for the 400 case.
	status, body = h.request(http.MethodGet, "/feed/trending?limit=999", "", token)
	if status != http.StatusBadRequest {
		t.Errorf("limit=999 = %d, want 400: %s", status, body)
	}
}
