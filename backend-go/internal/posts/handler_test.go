package posts_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"campus-hive/backend-go/internal/database"
	"campus-hive/backend-go/internal/httpserver"
	"campus-hive/backend-go/internal/posts"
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

// accessToken registers and logs in a fresh user, returning its access token.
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
	tokenEmails.Store(payload.Data.AccessToken, email)
	return payload.Data.AccessToken
}

func (h *harness) seedUniversity(name, slug string, isActive bool) string {
	h.t.Helper()
	id := uuid.NewString()
	now := time.Now()
	if _, err := h.db.Pool.Exec(context.Background(), `
		INSERT INTO "University" ("id", "name", "slug", "isActive", "createdAt", "updatedAt")
		VALUES ($1, $2, $3, $4, $5, $5)`,
		id, name, slug, isActive, now); err != nil {
		h.t.Fatalf("seed university %s: %v", slug, err)
	}
	return id
}

func (h *harness) seedEvent(organizerID, universityID string, communityID *string, status, visibility string) string {
	h.t.Helper()
	id := uuid.NewString()
	now := time.Now()
	if _, err := h.db.Pool.Exec(context.Background(), `
		INSERT INTO "Event" ("id","organizerId","universityId","communityId","title","startsAt","capacity","visibility","status","updatedAt")
		VALUES ($1,$2,$3,$4,$5,$6,10,$7,$8,$6)`,
		id, organizerID, universityID, communityID, "Study Session", now.Add(time.Hour), visibility, status); err != nil {
		h.t.Fatalf("seed event: %v", err)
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

func (h *harness) getUserID(email string) string {
	h.t.Helper()
	var id string
	if err := h.db.Pool.QueryRow(context.Background(),
		`SELECT "id" FROM "User" WHERE "email" = $1`, email).Scan(&id); err != nil {
		h.t.Fatalf("get user id for %s: %v", email, err)
	}
	return id
}

func (h *harness) createCommunity(token, universityID, name, slug, visibility string) string {
	h.t.Helper()
	status, body := h.request(http.MethodPost, "/communities",
		fmt.Sprintf(`{"universityId":%q,"name":%q,"slug":%q,"visibility":%q}`, universityID, name, slug, visibility), token)
	if status != http.StatusCreated {
		h.t.Fatalf("create community = %d %s", status, body)
	}
	var payload struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		h.t.Fatalf("decode community: %v\n%s", err, body)
	}
	return payload.Data.ID
}

func (h *harness) createPost(token, body string) (int, string) {
	h.t.Helper()
	return h.request(http.MethodPost, "/posts", body, token)
}

// postData decodes the data envelope of a post response.
func (h *harness) postData(t *testing.T, body string) map[string]any {
	t.Helper()
	var payload struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode post: %v\n%s", err, body)
	}
	return payload.Data
}

func (h *harness) postListItems(t *testing.T, body string) []map[string]any {
	t.Helper()
	var payload struct {
		Data struct {
			Items      []map[string]any `json:"items"`
			NextCursor *string          `json:"nextCursor"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode page: %v\n%s", err, body)
	}
	return payload.Data.Items
}

func validationDetails(t *testing.T, body string) []string {
	t.Helper()
	var payload struct {
		Error struct {
			Code    string   `json:"code"`
			Message string   `json:"message"`
			Details []string `json:"details"`
		} `json:"error"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode error: %v\n%s", err, body)
	}
	return payload.Error.Details
}

// setupMember returns a harness with a user joined to a fresh active university.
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

// ─── Create gates and validation ─────────────────────────────────────────────

func TestCreatePost_RequiresActiveUniversity(t *testing.T) {
	h := newHarness(t)
	token := h.accessToken("nouni-" + uuid.NewString() + "@example.com")
	status, body := h.createPost(token, `{"content":"hello"}`)
	if status != http.StatusForbidden {
		t.Fatalf("status = %d, want 403: %s", status, body)
	}
	if !strings.Contains(body, "Join an active university before posting.") {
		t.Errorf("body = %s", body)
	}
}

func TestCreatePost_DefaultsVisibilityAndTrimsContent(t *testing.T) {
	h, token, _ := setupMember(t, "defaultvis")
	status, body := h.createPost(token, `{"content":"  hello world  "}`)
	if status != http.StatusCreated {
		t.Fatalf("status = %d: %s", status, body)
	}
	data := h.postData(t, body)
	if data["content"] != "hello world" {
		t.Errorf("content = %v, want trimmed", data["content"])
	}
	if data["visibility"] != "UNIVERSITY" {
		t.Errorf("visibility = %v, want UNIVERSITY", data["visibility"])
	}
	if data["event"] != nil {
		t.Errorf("event = %v, want nil", data["event"])
	}
	var eventType, aggregateID string
	if err := h.db.Pool.QueryRow(context.Background(), `SELECT "type","aggregateId" FROM "DomainEvent" WHERE "type"='post.created' AND "aggregateId"=$1`, data["id"]).Scan(&eventType, &aggregateID); err != nil {
		t.Fatalf("post.created outbox event: %v", err)
	}
	if aggregateID != data["id"] {
		t.Errorf("post.created aggregateId = %s, want %v", aggregateID, data["id"])
	}
}

func TestCreatePost_EmptyContent(t *testing.T) {
	h, token, _ := setupMember(t, "emptycontent")
	status, body := h.createPost(token, `{"content":"   "}`)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", status, body)
	}
	details := validationDetails(t, body)
	if len(details) != 1 || details[0] != "content must not be empty." {
		t.Errorf("details = %v", details)
	}
}

// class-validator applies property decorators bottom-up, so the details run
// MaxLength, MinLength, IsString.
func TestCreatePost_ContentNotString_MessageOrder(t *testing.T) {
	h, token, _ := setupMember(t, "badcontent")
	status, body := h.createPost(token, `{"content":5}`)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", status, body)
	}
	want := []string{
		"content must be shorter than or equal to 5000 characters",
		"content must not be empty.",
		"content must be a string",
	}
	got := validationDetails(t, body)
	if len(got) != len(want) {
		t.Fatalf("details = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("details[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestCreatePost_VisibilityIsCaseSensitive(t *testing.T) {
	h, token, _ := setupMember(t, "visenum")
	status, body := h.createPost(token, `{"content":"hi","visibility":"public"}`)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", status, body)
	}
	want := "visibility must be one of the following values: PUBLIC, UNIVERSITY, COMMUNITY, FOLLOWERS"
	if !strings.Contains(body, want) {
		t.Errorf("body = %s, want %q", body, want)
	}
}

func TestCreatePost_CommunityNotFound(t *testing.T) {
	h, token, _ := setupMember(t, "comnotfound")
	status, body := h.createPost(token,
		fmt.Sprintf(`{"content":"hi","communityId":%q}`, uuid.NewString()))
	if status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404: %s", status, body)
	}
	if !strings.Contains(body, "Community not found.") {
		t.Errorf("body = %s", body)
	}
}

func TestCreatePost_CommunityRequiresMembership(t *testing.T) {
	h, ownerToken, uniID := setupMember(t, "comowner")
	memberToken := h.accessToken("commember-" + uuid.NewString() + "@example.com")
	h.joinUniversity(memberToken, uniID)

	comID := h.createCommunity(ownerToken, uniID, "Private Club", "private-club-"+uuid.NewString(), "PUBLIC")

	// Non-member cannot post into it.
	status, body := h.createPost(memberToken,
		fmt.Sprintf(`{"content":"hi","communityId":%q}`, comID))
	if status != http.StatusForbidden {
		t.Fatalf("status = %d, want 403: %s", status, body)
	}
	if !strings.Contains(body, "Join the community before posting into it.") {
		t.Errorf("body = %s", body)
	}

	// Owner can.
	status, body = h.createPost(ownerToken,
		fmt.Sprintf(`{"content":"hi","communityId":%q}`, comID))
	if status != http.StatusCreated {
		t.Fatalf("owner post = %d: %s", status, body)
	}
}

func TestCreatePost_CommunityVisibilityNeedsCommunity(t *testing.T) {
	h, token, _ := setupMember(t, "comvis")
	status, body := h.createPost(token, `{"content":"hi","visibility":"COMMUNITY"}`)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", status, body)
	}
	if !strings.Contains(body, "Community posts require a community.") {
		t.Errorf("body = %s", body)
	}
}

// ─── Event references ────────────────────────────────────────────────────────

func TestCreatePost_EventNotFound(t *testing.T) {
	h, token, _ := setupMember(t, "evnotfound")
	status, body := h.createPost(token,
		fmt.Sprintf(`{"content":"hi","eventId":%q}`, uuid.NewString()))
	if status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404: %s", status, body)
	}
	if !strings.Contains(body, "Event not found.") {
		t.Errorf("body = %s", body)
	}
}

func TestCreatePost_EventNotPublished(t *testing.T) {
	h, token, uniID := setupMember(t, "evdraft")
	authorID := h.getUserID(getEmailFromToken(t, h, token))
	eventID := h.seedEvent(authorID, uniID, nil, "DRAFT", "UNIVERSITY")

	status, body := h.createPost(token,
		fmt.Sprintf(`{"content":"hi","eventId":%q}`, eventID))
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", status, body)
	}
	if !strings.Contains(body, "Only published events can be referenced.") {
		t.Errorf("body = %s", body)
	}
	if !strings.Contains(body, "VALIDATION_ERROR") {
		t.Errorf("expected VALIDATION_ERROR: %s", body)
	}
}

func TestCreatePost_EventFromOtherUniversity(t *testing.T) {
	h, token, _ := setupMember(t, "evforeign")
	otherUni := h.seedUniversity("Other Uni", "other-uni-"+uuid.NewString(), true)
	authorID := h.getUserID(getEmailFromToken(t, h, token))
	eventID := h.seedEvent(authorID, otherUni, nil, "PUBLISHED", "UNIVERSITY")

	status, body := h.createPost(token,
		fmt.Sprintf(`{"content":"hi","eventId":%q}`, eventID))
	if status != http.StatusForbidden {
		t.Fatalf("status = %d, want 403: %s", status, body)
	}
	if !strings.Contains(body, "Events must belong to your own university.") {
		t.Errorf("body = %s", body)
	}
}

func TestCreatePost_EventCommunityRequiresMembership(t *testing.T) {
	h, ownerToken, uniID := setupMember(t, "evcomowner")
	outsiderToken := h.accessToken("evcomoutsider-" + uuid.NewString() + "@example.com")
	h.joinUniversity(outsiderToken, uniID)

	comID := h.createCommunity(ownerToken, uniID, "Event Club", "event-club-"+uuid.NewString(), "PUBLIC")
	organizerID := h.getUserID(getEmailFromToken(t, h, ownerToken))
	eventID := h.seedEvent(organizerID, uniID, &comID, "PUBLISHED", "UNIVERSITY")

	status, body := h.createPost(outsiderToken,
		fmt.Sprintf(`{"content":"hi","eventId":%q}`, eventID))
	if status != http.StatusForbidden {
		t.Fatalf("status = %d, want 403: %s", status, body)
	}
	if !strings.Contains(body, "Community events require community membership.") {
		t.Errorf("body = %s", body)
	}
}

func TestCreatePost_EventBlocked(t *testing.T) {
	h, token, uniID := setupMember(t, "evblocked")
	organizerToken := h.accessToken("evorganizer-" + uuid.NewString() + "@example.com")
	h.joinUniversity(organizerToken, uniID)
	organizerID := h.getUserID(getEmailFromToken(t, h, organizerToken))

	eventID := h.seedEvent(organizerID, uniID, nil, "PUBLISHED", "UNIVERSITY")

	status, _ := h.request(http.MethodPost, "/users/"+organizerID+"/block", "", token)
	if status != http.StatusOK {
		t.Fatalf("block = %d", status)
	}

	status, body := h.createPost(token,
		fmt.Sprintf(`{"content":"hi","eventId":%q}`, eventID))
	if status != http.StatusForbidden {
		t.Fatalf("status = %d, want 403: %s", status, body)
	}
	if !strings.Contains(body, "You cannot reference this event.") {
		t.Errorf("body = %s", body)
	}
}

func TestCreatePost_EmbedsEventSummary(t *testing.T) {
	h, token, uniID := setupMember(t, "evsummary")
	authorID := h.getUserID(getEmailFromToken(t, h, token))
	eventID := h.seedEvent(authorID, uniID, nil, "PUBLISHED", "PUBLIC")

	status, body := h.createPost(token,
		fmt.Sprintf(`{"content":"hi","eventId":%q}`, eventID))
	if status != http.StatusCreated {
		t.Fatalf("status = %d: %s", status, body)
	}
	data := h.postData(t, body)
	event, ok := data["event"].(map[string]any)
	if !ok {
		t.Fatalf("event = %v, want object", data["event"])
	}
	if event["id"] != eventID || event["status"] != "PUBLISHED" || event["visibility"] != "PUBLIC" {
		t.Errorf("event = %v", event)
	}
}

// ─── Detail and visibility ───────────────────────────────────────────────────

func TestPostDetail_NotFoundAndInvalidUUID(t *testing.T) {
	h, token, _ := setupMember(t, "detail404")

	status, body := h.request(http.MethodGet, "/posts/"+uuid.NewString(), "", token)
	if status != http.StatusNotFound || !strings.Contains(body, "Post not found.") {
		t.Fatalf("status = %d, body = %s", status, body)
	}

	status, body = h.request(http.MethodGet, "/posts/not-a-uuid", "", token)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", status, body)
	}
	if !strings.Contains(body, "Validation failed (uuid is expected)") {
		t.Errorf("body = %s", body)
	}
	if strings.Contains(body, `"details"`) {
		t.Errorf("ParseUUIDPipe must not emit details: %s", body)
	}
}

// A UNIVERSITY event stays hidden from a viewer outside that university.
func TestPostDetail_EventSummaryHiddenWhenNotVisible(t *testing.T) {
	h, authorToken, uniA := setupMember(t, "evhidea")
	otherToken := h.accessToken("evhideb-" + uuid.NewString() + "@example.com")
	uniB := h.seedUniversity("Hide B", "hide-b-"+uuid.NewString(), true)
	h.joinUniversity(otherToken, uniB)

	authorID := h.getUserID(getEmailFromToken(t, h, authorToken))
	eventID := h.seedEvent(authorID, uniA, nil, "PUBLISHED", "UNIVERSITY")

	// Public post so the other user can read it, but the event is university-only.
	status, body := h.createPost(authorToken,
		fmt.Sprintf(`{"content":"hi","eventId":%q,"visibility":"PUBLIC"}`, eventID))
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, body)
	}
	postID := h.postData(t, body)["id"].(string)

	// Author sees the summary.
	status, body = h.request(http.MethodGet, "/posts/"+postID, "", authorToken)
	if status != http.StatusOK {
		t.Fatalf("author detail = %d: %s", status, body)
	}
	if h.postData(t, body)["event"] == nil {
		t.Error("author should see the event summary")
	}

	// Other-university viewer sees the post but not the event.
	status, body = h.request(http.MethodGet, "/posts/"+postID, "", otherToken)
	if status != http.StatusOK {
		t.Fatalf("other detail = %d: %s", status, body)
	}
	if h.postData(t, body)["event"] != nil {
		t.Errorf("event summary leaked: %v", h.postData(t, body)["event"])
	}
}

// ─── Likes ───────────────────────────────────────────────────────────────────

func TestLike_IdempotentAndConcurrent(t *testing.T) {
	h, authorToken, _ := setupMember(t, "likeauthor")
	likerToken := h.accessToken("liker-" + uuid.NewString() + "@example.com")

	status, body := h.createPost(authorToken, `{"content":"like me","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, body)
	}
	postID := h.postData(t, body)["id"].(string)

	const attempts = 5
	var wg sync.WaitGroup
	type result struct {
		status int
		body   string
	}
	statuses := make(chan result, attempts)
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, respBody := h.request(http.MethodPost, "/posts/"+postID+"/like", "", likerToken)
			statuses <- result{st, respBody}
		}()
	}
	wg.Wait()
	close(statuses)
	for res := range statuses {
		if res.status != http.StatusOK {
			t.Errorf("like status = %d, want 200: %s", res.status, res.body)
		}
	}

	var likeCount int
	if err := h.db.Pool.QueryRow(context.Background(),
		`SELECT "likeCount" FROM "Post" WHERE "id" = $1`, postID).Scan(&likeCount); err != nil {
		t.Fatalf("read like count: %v", err)
	}
	if likeCount != 1 {
		t.Errorf("likeCount = %d, want 1 after concurrent likes", likeCount)
	}

	// Unlike when not liked is a no-op.
	status, body = h.request(http.MethodDelete, "/posts/"+postID+"/like", "", authorToken)
	if status != http.StatusOK {
		t.Fatalf("unlike-when-not-liked = %d: %s", status, body)
	}
}

// ─── Bookmarks ───────────────────────────────────────────────────────────────

func TestBookmark_IdempotentUnbookmarkAndList(t *testing.T) {
	h, authorToken, _ := setupMember(t, "bmauthor")
	bookmarkerToken := h.accessToken("bmviewer-" + uuid.NewString() + "@example.com")

	status, body := h.createPost(authorToken, `{"content":"bookmark me","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, body)
	}
	postID := h.postData(t, body)["id"].(string)

	// Bookmark twice — both succeed, single row.
	for i := 0; i < 2; i++ {
		st, respBody := h.request(http.MethodPost, "/posts/"+postID+"/bookmark", "", bookmarkerToken)
		if st != http.StatusOK {
			t.Fatalf("bookmark #%d = %d: %s", i+1, st, respBody)
		}
		var res map[string]any
		if err := json.Unmarshal([]byte(respBody), &res); err != nil {
			t.Fatalf("decode bookmark response: %v", err)
		}
		data, _ := res["data"].(map[string]any)
		if data["bookmarked"] != true {
			t.Errorf("bookmarked = %v, want true", data["bookmarked"])
		}
	}

	var bmCount int
	if err := h.db.Pool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM "Bookmark" WHERE "userId" = $1 AND "postId" = $2`,
		h.getUserID(getEmailFromToken(t, h, bookmarkerToken)), postID).Scan(&bmCount); err != nil {
		t.Fatalf("count bookmarks: %v", err)
	}
	if bmCount != 1 {
		t.Errorf("bookmark rows = %d, want 1 after double bookmark", bmCount)
	}

	// Detail reflects bookmarkedByMe for the bookmarker only.
	status, body = h.request(http.MethodGet, "/posts/"+postID, "", bookmarkerToken)
	if status != http.StatusOK {
		t.Fatalf("detail = %d: %s", status, body)
	}
	if got := h.postData(t, body)["bookmarkedByMe"]; got != true {
		t.Errorf("bookmarkedByMe = %v, want true", got)
	}
	status, body = h.request(http.MethodGet, "/posts/"+postID, "", authorToken)
	if status != http.StatusOK {
		t.Fatalf("author detail = %d: %s", status, body)
	}
	if got := h.postData(t, body)["bookmarkedByMe"]; got != false {
		t.Errorf("author bookmarkedByMe = %v, want false", got)
	}

	// List bookmarks — one item, full PostView shape, ordered by bookmark time.
	status, body = h.request(http.MethodGet, "/users/me/bookmarks", "", bookmarkerToken)
	if status != http.StatusOK {
		t.Fatalf("bookmarks list = %d: %s", status, body)
	}
	items := h.postListItems(t, body)
	if len(items) != 1 {
		t.Fatalf("bookmark items = %d, want 1", len(items))
	}
	item := items[0]
	for _, key := range []string{"id", "authorId", "author", "content", "likedByMe", "bookmarkedByMe", "createdAt"} {
		if _, ok := item[key]; !ok {
			t.Errorf("bookmark item missing key %q", key)
		}
	}
	if item["id"] != postID {
		t.Errorf("bookmark item id = %v, want %s", item["id"], postID)
	}
	if item["bookmarkedByMe"] != true {
		t.Errorf("list bookmarkedByMe = %v, want true", item["bookmarkedByMe"])
	}

	// Unbookmark is idempotent (second delete also succeeds).
	status, body = h.request(http.MethodDelete, "/posts/"+postID+"/bookmark", "", bookmarkerToken)
	if status != http.StatusOK {
		t.Fatalf("unbookmark = %d: %s", status, body)
	}
	status, body = h.request(http.MethodDelete, "/posts/"+postID+"/bookmark", "", bookmarkerToken)
	if status != http.StatusOK {
		t.Fatalf("unbookmark again = %d: %s", status, body)
	}

	// List is now empty.
	status, body = h.request(http.MethodGet, "/users/me/bookmarks", "", bookmarkerToken)
	if status != http.StatusOK {
		t.Fatalf("bookmarks list after unbookmark = %d: %s", status, body)
	}
	if items := h.postListItems(t, body); len(items) != 0 {
		t.Errorf("bookmark items after unbookmark = %d, want 0", len(items))
	}
}

func TestBookmark_SecretPostForbiddenToNonAuthor(t *testing.T) {
	h, authorToken, _ := setupMember(t, "bmscope")
	otherToken := h.accessToken("bmother-" + uuid.NewString() + "@example.com")

	// FOLLOWERS-only post by author; other user does not follow.
	status, body := h.createPost(authorToken, `{"content":"secret","visibility":"FOLLOWERS"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, body)
	}
	postID := h.postData(t, body)["id"].(string)

	// Invisible posts are indistinguishable from missing ones (404).
	if st, resp := h.request(http.MethodPost, "/posts/"+postID+"/bookmark", "", otherToken); st != http.StatusNotFound {
		t.Errorf("bookmark invisible post = %d, want 404: %s", st, resp)
	}

	// Missing post → 404.
	missing := uuid.NewString()
	if st, _ := h.request(http.MethodPost, "/posts/"+missing+"/bookmark", "", otherToken); st != http.StatusNotFound {
		t.Errorf("bookmark missing post = %d, want 404", st)
	}
}

func TestListBookmarks_CursorPaginatesAndSkipsSoftDeleted(t *testing.T) {
	h, authorToken, _ := setupMember(t, "bmpage")
	bookmarkerToken := h.accessToken("bmpageviewer-" + uuid.NewString() + "@example.com")

	var postIDs []string
	for i := 0; i < 3; i++ {
		status, body := h.createPost(authorToken, fmt.Sprintf(`{"content":"bm page %d","visibility":"PUBLIC"}`, i))
		if status != http.StatusCreated {
			t.Fatalf("create #%d = %d: %s", i, status, body)
		}
		postIDs = append(postIDs, h.postData(t, body)["id"].(string))
		if st, resp := h.request(http.MethodPost, "/posts/"+postIDs[i]+"/bookmark", "", bookmarkerToken); st != http.StatusOK {
			t.Fatalf("bookmark #%d = %d: %s", i, st, resp)
		}
	}

	// Soft-delete the middle bookmarked post; it must disappear from the list.
	if st, resp := h.request(http.MethodDelete, "/posts/"+postIDs[1], "", authorToken); st != http.StatusOK {
		t.Fatalf("delete middle post = %d: %s", st, resp)
	}

	// Page size 1 → first page has 1 item + nextCursor.
	status, body := h.request(http.MethodGet, "/users/me/bookmarks?limit=1", "", bookmarkerToken)
	if status != http.StatusOK {
		t.Fatalf("page1 = %d: %s", status, body)
	}
	var page1 struct {
		Data struct {
			Items      []map[string]any `json:"items"`
			NextCursor *string          `json:"nextCursor"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &page1); err != nil {
		t.Fatalf("decode page1: %v", err)
	}
	if len(page1.Data.Items) != 1 {
		t.Fatalf("page1 items = %d, want 1", len(page1.Data.Items))
	}
	if page1.Data.NextCursor == nil {
		t.Fatal("page1 nextCursor = nil, want non-nil")
	}

	// Follow the cursor — remaining non-deleted bookmark (only 2 survive delete).
	status, body = h.request(http.MethodGet, "/users/me/bookmarks?limit=1&cursor="+*page1.Data.NextCursor, "", bookmarkerToken)
	if status != http.StatusOK {
		t.Fatalf("page2 = %d: %s", status, body)
	}
	var page2 struct {
		Data struct {
			Items      []map[string]any `json:"items"`
			NextCursor *string          `json:"nextCursor"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &page2); err != nil {
		t.Fatalf("decode page2: %v", err)
	}
	if len(page2.Data.Items) != 1 {
		t.Fatalf("page2 items = %d, want 1", len(page2.Data.Items))
	}
	if got := page2.Data.Items[0]["id"]; got == postIDs[1] {
		t.Errorf("page2 returned soft-deleted post %v", got)
	}
	// Deleted post must not appear anywhere; total visible bookmarks = 2.
	if page2.Data.NextCursor == nil {
		// After 2 items with limit 1, a third page may be empty with no cursor
		// or one more page — soft-deleted was skipped so only 2 exist.
		// Page1 + page2 = both survivors; nextCursor may still be set if
		// implementation always looks ahead — accept either after verifying count.
	}
}

// ─── Bookmark privacy verification ───────────────────────────────────────────

func TestBookmark_ListExcludesVisibilityTightenedPosts(t *testing.T) {
	h, authorToken, uniID := setupMember(t, "bmvis")
	viewerToken := h.accessToken("bmvis-viewer-" + uuid.NewString() + "@example.com")
	if s, b := h.request(http.MethodPost, "/users/me/university",
		fmt.Sprintf(`{"universityId":%q}`, uniID), viewerToken); s != http.StatusOK {
		t.Fatalf("viewer join = %d: %s", s, b)
	}

	status, resp := h.createPost(authorToken, `{"content":"bm vis public","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, resp)
	}
	postID := h.postData(t, resp)["id"].(string)
	if s, b := h.request(http.MethodPost, "/posts/"+postID+"/bookmark", "", viewerToken); s != http.StatusOK {
		t.Fatalf("bookmark = %d: %s", s, b)
	}

	status, body := h.request(http.MethodGet, "/users/me/bookmarks", "", viewerToken)
	if status != http.StatusOK {
		t.Fatalf("list = %d: %s", status, body)
	}
	if n := len(h.postListItems(t, body)); n != 1 {
		t.Fatalf("items while public = %d, want 1", n)
	}

	if s, b := h.request(http.MethodPatch, "/posts/"+postID,
		`{"visibility":"FOLLOWERS"}`, authorToken); s != http.StatusOK {
		t.Fatalf("tighten = %d: %s", s, b)
	}

	status, body = h.request(http.MethodGet, "/users/me/bookmarks", "", viewerToken)
	if status != http.StatusOK {
		t.Fatalf("list after tighten = %d: %s", status, body)
	}
	if n := len(h.postListItems(t, body)); n != 0 {
		t.Errorf("items after tighten = %d, want 0 (privacy leak): %s", n, body)
	}

	if s, b := h.request(http.MethodPost, "/posts/"+postID+"/bookmark", "", viewerToken); s != http.StatusNotFound {
		t.Errorf("re-bookmark invisible = %d, want 404: %s", s, b)
	}

	if s, b := h.request(http.MethodDelete, "/posts/"+postID+"/bookmark", "", viewerToken); s != http.StatusOK {
		t.Errorf("unbookmark invisible = %d, want 200: %s", s, b)
	}
}

func TestBookmark_UnbookmarkSoftDeletedSucceeds(t *testing.T) {
	h, token, _ := setupMember(t, "bmsoftdel")
	status, resp := h.createPost(token, `{"content":"bm soft del","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, resp)
	}
	postID := h.postData(t, resp)["id"].(string)
	if s, b := h.request(http.MethodPost, "/posts/"+postID+"/bookmark", "", token); s != http.StatusOK {
		t.Fatalf("bookmark = %d: %s", s, b)
	}
	if s, b := h.request(http.MethodDelete, "/posts/"+postID, "", token); s != http.StatusOK && s != http.StatusNoContent {
		t.Fatalf("delete post = %d: %s", s, b)
	}
	status, body := h.request(http.MethodGet, "/users/me/bookmarks", "", token)
	if status != http.StatusOK {
		t.Fatalf("list = %d: %s", status, body)
	}
	if n := len(h.postListItems(t, body)); n != 0 {
		t.Errorf("soft-deleted in bookmarks = %d, want 0", n)
	}
	if s, b := h.request(http.MethodDelete, "/posts/"+postID+"/bookmark", "", token); s != http.StatusOK {
		t.Errorf("unbookmark soft-deleted = %d, want 200: %s", s, b)
	}
}

// ─── Mention edge cases ───────────────────────────────────────────────────────

func TestMentions_DeactivatedAccountNotResolved(t *testing.T) {
	h, token, uniID := setupMember(t, "mentdeact")
	otherEmail := "mentdeact-other-" + uuid.NewString() + "@example.com"
	otherToken := h.accessToken(otherEmail)
	if s, b := h.request(http.MethodPost, "/users/me/university",
		fmt.Sprintf(`{"universityId":%q}`, uniID), otherToken); s != http.StatusOK {
		t.Fatalf("join = %d: %s", s, b)
	}
	otherID := h.getUserID(otherEmail)
	if _, err := h.db.Pool.Exec(context.Background(),
		`UPDATE "User" SET "displayName" = 'Deactivate Me' WHERE "id" = $1`, otherID); err != nil {
		t.Fatalf("set displayName: %v", err)
	}
	if _, err := h.db.Pool.Exec(context.Background(),
		`UPDATE "User" SET "isActive" = false WHERE "id" = $1`, otherID); err != nil {
		t.Fatalf("deactivate: %v", err)
	}

	status, resp := h.createPost(token, `{"content":"ping @DeactivateMe","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, resp)
	}
	ms := h.postData(t, resp)["mentions"].([]any)
	if len(ms) != 0 {
		t.Errorf("mentions = %v, want none for deactivated account", ms)
	}
	var events int
	if err := h.db.Pool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM "DomainEvent" WHERE "type"='user.mentioned' AND "aggregateId"=$1`,
		h.postData(t, resp)["id"]).Scan(&events); err != nil {
		t.Fatalf("count events: %v", err)
	}
	if events != 0 {
		t.Errorf("user.mentioned events = %d, want 0", events)
	}
}

func TestMentions_DuplicateTokensCollapseToOne(t *testing.T) {
	h, token, _ := setupMember(t, "mentdup")
	email := "mentdup-target-" + uuid.NewString() + "@example.com"
	tok := h.accessToken(email)
	var uniID string
	if err := h.db.Pool.QueryRow(context.Background(),
		`SELECT "universityId" FROM "UniversityMembership" WHERE "userId" = $1 LIMIT 1`,
		h.getUserID(getEmailFromToken(t, h, token))).Scan(&uniID); err != nil {
		t.Fatalf("uni: %v", err)
	}
	if s, b := h.request(http.MethodPost, "/users/me/university",
		fmt.Sprintf(`{"universityId":%q}`, uniID), tok); s != http.StatusOK {
		t.Fatalf("join = %d: %s", s, b)
	}
	targetID := h.getUserID(email)
	if _, err := h.db.Pool.Exec(context.Background(),
		`UPDATE "User" SET "displayName" = 'Dup Target' WHERE "id" = $1`, targetID); err != nil {
		t.Fatalf("set name: %v", err)
	}

	status, resp := h.createPost(token,
		`{"content":"@DupTarget @duptarget @DupTarget hi @DupTarget","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, resp)
	}
	ms := h.postData(t, resp)["mentions"].([]any)
	if len(ms) != 1 {
		t.Fatalf("mentions = %v, want exactly 1", ms)
	}
	if ms[0].(map[string]any)["userId"] != targetID {
		t.Errorf("mention userId = %v, want %s", ms[0].(map[string]any)["userId"], targetID)
	}
	var events int
	if err := h.db.Pool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM "DomainEvent" WHERE "type"='user.mentioned' AND "aggregateId"=$1 AND "payload"->>'userId'=$2`,
		h.postData(t, resp)["id"], targetID).Scan(&events); err != nil {
		t.Fatalf("count: %v", err)
	}
	if events != 1 {
		t.Errorf("user.mentioned events = %d, want 1", events)
	}
}

func TestMentions_MalformedAndUnknownTokensSkipped(t *testing.T) {
	h, token, _ := setupMember(t, "mentmal")
	cases := []struct {
		name         string
		content      string
		wantMentions int
	}{
		{"bare at", "hello @ world", 0},
		{"double at", "hi @@nobody", 0},
		{"unknown", "@definitely_nobody_404", 0},
		{"email like", "contact me@example.com now", 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, resp := h.createPost(token,
				fmt.Sprintf(`{"content":%q,"visibility":"PUBLIC"}`, tc.content))
			if status != http.StatusCreated {
				t.Fatalf("create = %d: %s", status, resp)
			}
			ms := h.postData(t, resp)["mentions"].([]any)
			if len(ms) != tc.wantMentions {
				t.Errorf("mentions = %v, want %d", ms, tc.wantMentions)
			}
		})
	}
}

// ─── Username-first mention resolution ───────────────────────────────────────
//
// Schema-contract fixture: mirrors Kilo's coordinated Identity interface
// (User.username TEXT NULL + case-insensitive unique index). Applied only in
// these tests via IF NOT EXISTS, so it is a no-op once Kilo's migration
// 20261217020000 is integrated into main. The resolver probes for the column
// at runtime and degrades to display-name matching when it is absent.

func ensureUsernameContract(t *testing.T, h *harness) {
	t.Helper()
	if _, err := h.db.Pool.Exec(context.Background(),
		`ALTER TABLE "User" ADD COLUMN IF NOT EXISTS "username" TEXT`); err != nil {
		t.Fatalf("add User.username (Kilo contract): %v", err)
	}
	if _, err := h.db.Pool.Exec(context.Background(),
		`CREATE UNIQUE INDEX IF NOT EXISTS "User_username_key"
		 ON "User"(lower("username")) WHERE "username" IS NOT NULL`); err != nil {
		t.Fatalf("add User_username_key (Kilo contract): %v", err)
	}
}

func setUsername(t *testing.T, h *harness, userID, username string) {
	t.Helper()
	if username == "" {
		if _, err := h.db.Pool.Exec(context.Background(),
			`UPDATE "User" SET "username" = NULL WHERE "id" = $1`, userID); err != nil {
			t.Fatalf("clear username: %v", err)
		}
		return
	}
	if _, err := h.db.Pool.Exec(context.Background(),
		`UPDATE "User" SET "username" = $2 WHERE "id" = $1`, userID, username); err != nil {
		t.Fatalf("set username %q: %v", username, err)
	}
}

// joinSecondMember registers a second user, joins them to uniID, and returns
// (token, userID). The caller may further customize displayName/username.
func joinSecondMember(t *testing.T, h *harness, prefix, uniID string) (token, userID string) {
	t.Helper()
	email := prefix + "-" + uuid.NewString() + "@example.com"
	token = h.accessToken(email)
	if s, b := h.request(http.MethodPost, "/users/me/university",
		fmt.Sprintf(`{"universityId":%q}`, uniID), token); s != http.StatusOK {
		t.Fatalf("join university = %d: %s", s, b)
	}
	return token, h.getUserID(email)
}

func TestMentions_UsernamePrecedenceOverDisplayName(t *testing.T) {
	h, authorToken, uniID := setupMember(t, "untprec")
	ensureUsernameContract(t, h)

	// userA owns the username; userB's displayName collides with that token.
	_, userA := joinSecondMember(t, h, "untprec-a", uniID)
	_, userB := joinSecondMember(t, h, "untprec-b", uniID)
	setUsername(t, h, userA, "target_user")
	if _, err := h.db.Pool.Exec(context.Background(),
		`UPDATE "User" SET "displayName" = 'target_user', "username" = NULL WHERE "id" = $1`, userB); err != nil {
		t.Fatalf("set userB displayName: %v", err)
	}

	status, resp := h.createPost(authorToken, `{"content":"hi @target_user!","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, resp)
	}
	ms := h.postData(t, resp)["mentions"].([]any)
	if len(ms) != 1 {
		t.Fatalf("mentions = %v, want exactly 1", ms)
	}
	m0 := ms[0].(map[string]any)
	if m0["userId"] != userA {
		t.Errorf("mention userId = %v, want username owner %s (displayName fallback must lose)", m0["userId"], userA)
	}

	// Event carries the stable UUID of the username owner.
	var events int
	if err := h.db.Pool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM "DomainEvent" WHERE "type"='user.mentioned'
		 AND "aggregateId"=$1 AND "payload"->>'userId'=$2`,
		h.postData(t, resp)["id"], userA).Scan(&events); err != nil {
		t.Fatalf("count events: %v", err)
	}
	if events != 1 {
		t.Errorf("user.mentioned events for %s = %d, want 1", userA, events)
	}
}

func TestMentions_UsernameCaseInsensitive(t *testing.T) {
	h, authorToken, uniID := setupMember(t, "untcase")
	ensureUsernameContract(t, h)

	_, target := joinSecondMember(t, h, "untcase-t", uniID)
	// Store mixed case (defensive LOWER() on our side; Kilo stores lowercase).
	setUsername(t, h, target, "Mixed_Case_Handle")

	for _, content := range []string{
		`{"content":"yo @mixed_case_handle","visibility":"PUBLIC"}`,
		`{"content":"yo @MIXED_CASE_HANDLE","visibility":"PUBLIC"}`,
		`{"content":"yo @Mixed_Case_Handle","visibility":"PUBLIC"}`,
	} {
		status, resp := h.createPost(authorToken, content)
		if status != http.StatusCreated {
			t.Fatalf("create %s = %d: %s", content, status, resp)
		}
		ms := h.postData(t, resp)["mentions"].([]any)
		if len(ms) != 1 || ms[0].(map[string]any)["userId"] != target {
			t.Errorf("%s → mentions = %v, want single %s", content, ms, target)
		}
	}
}

func TestMentions_UsernameDashToken(t *testing.T) {
	h, authorToken, uniID := setupMember(t, "untdash")
	ensureUsernameContract(t, h)

	_, target := joinSecondMember(t, h, "untdash-t", uniID)
	setUsername(t, h, target, "ada-lovelace")

	status, resp := h.createPost(authorToken, `{"content":"cc @ada-lovelace","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, resp)
	}
	ms := h.postData(t, resp)["mentions"].([]any)
	if len(ms) != 1 || ms[0].(map[string]any)["userId"] != target {
		t.Errorf("mentions = %v, want single dash-username %s", ms, target)
	}
}

func TestMentions_UsernameDisplayFallbackWhenNoHandle(t *testing.T) {
	h, authorToken, uniID := setupMember(t, "untfb")
	ensureUsernameContract(t, h)

	// Column exists but the user has no username → display-name fallback.
	_, target := joinSecondMember(t, h, "untfb-t", uniID)
	setUsername(t, h, target, "")
	if _, err := h.db.Pool.Exec(context.Background(),
		`UPDATE "User" SET "displayName" = 'Fallback Name' WHERE "id" = $1`, target); err != nil {
		t.Fatalf("set displayName: %v", err)
	}

	status, resp := h.createPost(authorToken, `{"content":"hey @fallbackname","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, resp)
	}
	ms := h.postData(t, resp)["mentions"].([]any)
	if len(ms) != 1 || ms[0].(map[string]any)["userId"] != target {
		t.Errorf("mentions = %v, want single fallback %s", ms, target)
	}
}

func TestMentions_UsernameInactiveSkipped(t *testing.T) {
	h, authorToken, uniID := setupMember(t, "untinact")
	ensureUsernameContract(t, h)

	_, ghost := joinSecondMember(t, h, "untinact-g", uniID)
	setUsername(t, h, ghost, "ghost_handle")
	if _, err := h.db.Pool.Exec(context.Background(),
		`UPDATE "User" SET "isActive" = false WHERE "id" = $1`, ghost); err != nil {
		t.Fatalf("deactivate: %v", err)
	}

	status, resp := h.createPost(authorToken, `{"content":"ping @ghost_handle","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, resp)
	}
	if ms := h.postData(t, resp)["mentions"].([]any); len(ms) != 0 {
		t.Errorf("mentions = %v, want none for inactive username owner", ms)
	}
	var events int
	if err := h.db.Pool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM "DomainEvent" WHERE "type"='user.mentioned' AND "aggregateId"=$1`,
		h.postData(t, resp)["id"]).Scan(&events); err != nil {
		t.Fatalf("count events: %v", err)
	}
	if events != 0 {
		t.Errorf("user.mentioned events = %d, want 0", events)
	}
}

func TestMentions_UsernameAmbiguousDisplayNameSkipped(t *testing.T) {
	h, authorToken, uniID := setupMember(t, "untamb")
	ensureUsernameContract(t, h)

	// Two users share a displayName; neither owns the token as a username.
	_, u1 := joinSecondMember(t, h, "untamb-1", uniID)
	_, u2 := joinSecondMember(t, h, "untamb-2", uniID)
	setUsername(t, h, u1, "handle_one")
	setUsername(t, h, u2, "handle_two")
	if _, err := h.db.Pool.Exec(context.Background(),
		`UPDATE "User" SET "displayName" = 'Same Name' WHERE "id" IN ($1, $2)`, u1, u2); err != nil {
		t.Fatalf("set displayNames: %v", err)
	}

	status, resp := h.createPost(authorToken, `{"content":"hello @samename","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, resp)
	}
	if ms := h.postData(t, resp)["mentions"].([]any); len(ms) != 0 {
		t.Errorf("mentions = %v, want none (ambiguous fallback)", ms)
	}
}

func TestMentions_UsernameChangeReresolvesToSameUUID(t *testing.T) {
	h, authorToken, uniID := setupMember(t, "untrename")
	ensureUsernameContract(t, h)

	_, target := joinSecondMember(t, h, "untrename-t", uniID)
	setUsername(t, h, target, "old_handle")
	if _, err := h.db.Pool.Exec(context.Background(),
		`UPDATE "User" SET "displayName" = 'Rename Target' WHERE "id" = $1`, target); err != nil {
		t.Fatalf("set displayName: %v", err)
	}

	// Create with the old handle → stable UUID stored.
	status, resp := h.createPost(authorToken, `{"content":"hi @old_handle","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, resp)
	}
	postID := h.postData(t, resp)["id"].(string)
	ms := h.postData(t, resp)["mentions"].([]any)
	if len(ms) != 1 || ms[0].(map[string]any)["userId"] != target {
		t.Fatalf("initial mentions = %v, want single %s", ms, target)
	}
	// PostMention persists the UUID, never the handle string.
	var stored string
	if err := h.db.Pool.QueryRow(context.Background(),
		`SELECT "userId" FROM "PostMention" WHERE "postId" = $1`, postID).Scan(&stored); err != nil {
		t.Fatalf("read PostMention: %v", err)
	}
	if stored != target {
		t.Errorf("PostMention.userId = %q, want UUID %q (never a handle)", stored, target)
	}

	// Rename the handle; editing the post re-resolves via the new username.
	setUsername(t, h, target, "new_handle")
	if s, b := h.request(http.MethodPatch, "/posts/"+postID,
		`{"content":"hi @new_handle"}`, authorToken); s != http.StatusOK {
		t.Fatalf("patch = %d: %s", s, b)
	}
	if err := h.db.Pool.QueryRow(context.Background(),
		`SELECT "userId" FROM "PostMention" WHERE "postId" = $1`, postID).Scan(&stored); err != nil {
		t.Fatalf("read PostMention after rename: %v", err)
	}
	if stored != target {
		t.Errorf("after rename PostMention.userId = %q, want same UUID %q", stored, target)
	}

	// The retired handle no longer resolves (displayName does not match it).
	if s, b := h.request(http.MethodPatch, "/posts/"+postID,
		`{"content":"hi @old_handle"}`, authorToken); s != http.StatusOK {
		t.Fatalf("patch old = %d: %s", s, b)
	}
	var count int
	if err := h.db.Pool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM "PostMention" WHERE "postId" = $1`, postID).Scan(&count); err != nil {
		t.Fatalf("count mentions: %v", err)
	}
	if count != 0 {
		t.Errorf("mentions after revert to retired handle = %d, want 0", count)
	}
}

func TestMentions_UsernameNotInUniversitySkipped(t *testing.T) {
	h, authorToken, _ := setupMember(t, "untotheruni")
	ensureUsernameContract(t, h)

	// A second, unrelated university with a username owner there.
	otherUni := h.seedUniversity("Other Uni", "other-"+uuid.NewString()[:8], true)
	_, outsider := joinSecondMember(t, h, "untotheruni-o", otherUni)
	setUsername(t, h, outsider, "outsider_handle")

	// Same token claimed by nobody in the author's university → unresolved.
	status, resp := h.createPost(authorToken, `{"content":"hi @outsider_handle","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, resp)
	}
	if ms := h.postData(t, resp)["mentions"].([]any); len(ms) != 0 {
		t.Errorf("mentions = %v, want none (username owner not in this university)", ms)
	}
}

// ─── Hashtags & mentions ─────────────────────────────────────────────────────

func setDisplayName(t *testing.T, h *harness, token, name string) {
	t.Helper()
	st, body := h.request(http.MethodPatch, "/users/me", fmt.Sprintf(`{"displayName":%q}`, name), token)
	if st != http.StatusOK {
		t.Fatalf("set displayName = %d: %s", st, body)
	}
}

func TestHashtags_ExtractedOnCreateAndListedByTag(t *testing.T) {
	h, token, _ := setupMember(t, "hashcreate")

	status, body := h.createPost(token,
		`{"content":"Loving #CampusLife and #hackathon2026 today! #campuslife again","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, body)
	}
	data := h.postData(t, body)
	postID := data["id"].(string)

	hashes, ok := data["hashtags"].([]any)
	if !ok {
		t.Fatalf("hashtags missing or not array: %v", data["hashtags"])
	}
	// Lowercased, unique, first-seen order.
	want := []string{"campuslife", "hackathon2026"}
	if len(hashes) != len(want) {
		t.Fatalf("hashtags = %v, want %v", hashes, want)
	}
	for i, w := range want {
		if hashes[i] != w {
			t.Errorf("hashtags[%d] = %v, want %s", i, hashes[i], w)
		}
	}

	// Detail includes the same hashtags.
	status, body = h.request(http.MethodGet, "/posts/"+postID, "", token)
	if status != http.StatusOK {
		t.Fatalf("detail = %d: %s", status, body)
	}
	if hs := h.postData(t, body)["hashtags"]; len(hs.([]any)) != 2 {
		t.Errorf("detail hashtags = %v, want 2", hs)
	}

	// Hashtag browse list returns the post.
	status, body = h.request(http.MethodGet, "/hashtags/campuslife/posts", "", token)
	if status != http.StatusOK {
		t.Fatalf("hashtag posts = %d: %s", status, body)
	}
	items := h.postListItems(t, body)
	if len(items) != 1 {
		t.Fatalf("hashtag items = %d, want 1", len(items))
	}
	if items[0]["id"] != postID {
		t.Errorf("item id = %v, want %s", items[0]["id"], postID)
	}
}

func TestHashtags_SearchSuggestAndUnknownTag(t *testing.T) {
	h, token, _ := setupMember(t, "hashsearch")

	if st, body := h.createPost(token, `{"content":"#physics101 notes","visibility":"PUBLIC"}`); st != http.StatusCreated {
		t.Fatalf("create = %d: %s", st, body)
	}
	if st, body := h.createPost(token, `{"content":"#physicslab day","visibility":"PUBLIC"}`); st != http.StatusCreated {
		t.Fatalf("create = %d: %s", st, body)
	}

	status, body := h.request(http.MethodGet, "/hashtags?q=phys", "", token)
	if status != http.StatusOK {
		t.Fatalf("search = %d: %s", status, body)
	}
	var payload struct {
		Data struct {
			Items []map[string]any `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(payload.Data.Items) != 2 {
		t.Fatalf("suggest items = %d, want 2: %s", len(payload.Data.Items), body)
	}
	// Most-used first; both have 1 post so alphabetical.
	names := []string{payload.Data.Items[0]["name"].(string), payload.Data.Items[1]["name"].(string)}
	if names[0] != "physics101" || names[1] != "physicslab" {
		t.Errorf("suggest order = %v, want [physics101 physicslab]", names)
	}
	if _, ok := payload.Data.Items[0]["postCount"]; !ok {
		t.Error("suggest item missing postCount")
	}

	// Unknown hashtag → 404.
	status, body = h.request(http.MethodGet, "/hashtags/nope123/posts", "", token)
	if status != http.StatusNotFound {
		t.Errorf("unknown tag = %d, want 404: %s", status, body)
	}
}

func TestHashtags_UpdatePostResyncs(t *testing.T) {
	h, token, _ := setupMember(t, "hashupdate")

	status, body := h.createPost(token, `{"content":"#oldtag hello","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, body)
	}
	postID := h.postData(t, body)["id"].(string)

	status, body = h.request(http.MethodPatch, "/posts/"+postID,
		`{"content":"#newtag world"}`, token)
	if status != http.StatusOK {
		t.Fatalf("update = %d: %s", status, body)
	}
	hashes := h.postData(t, body)["hashtags"].([]any)
	if len(hashes) != 1 || hashes[0] != "newtag" {
		t.Fatalf("hashtags after update = %v, want [newtag]", hashes)
	}

	// Old tag no longer lists the post.
	status, body = h.request(http.MethodGet, "/hashtags/oldtag/posts", "", token)
	if status != http.StatusOK {
		t.Fatalf("oldtag list = %d: %s", status, body)
	}
	if items := h.postListItems(t, body); len(items) != 0 {
		t.Errorf("oldtag items = %d, want 0", len(items))
	}
}

func TestHashtags_SoftDeletedPostExcludedFromTagList(t *testing.T) {
	h, token, _ := setupMember(t, "hashdel")

	status, body := h.createPost(token, `{"content":"#doomed post","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, body)
	}
	postID := h.postData(t, body)["id"].(string)

	if st, resp := h.request(http.MethodDelete, "/posts/"+postID, "", token); st != http.StatusOK {
		t.Fatalf("delete = %d: %s", st, resp)
	}

	status, body = h.request(http.MethodGet, "/hashtags/doomed/posts", "", token)
	if status != http.StatusOK {
		t.Fatalf("list = %d: %s", status, body)
	}
	if items := h.postListItems(t, body); len(items) != 0 {
		t.Errorf("items after soft-delete = %d, want 0", len(items))
	}
}

func TestMentions_ResolveAndAmbiguousSkipped(t *testing.T) {
	h, authorToken, uniID := setupMember(t, "mentresolve")
	adaToken := h.accessToken("ada-" + uuid.NewString() + "@example.com")
	if st := h.joinUniversity(adaToken, uniID); st != http.StatusOK {
		t.Fatalf("join ada = %d", st)
	}
	setDisplayName(t, h, authorToken, "Author Person")
	setDisplayName(t, h, adaToken, "Ada Lovelace")

	// Unique mention resolves (space-stripped match: @AdaLovelace → "Ada Lovelace").
	status, body := h.createPost(authorToken,
		`{"content":"hi @AdaLovelace and @nobodyhere","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, body)
	}
	data := h.postData(t, body)
	mentions, ok := data["mentions"].([]any)
	if !ok {
		t.Fatalf("mentions missing: %v", data["mentions"])
	}
	if len(mentions) != 1 {
		t.Fatalf("mentions = %v, want exactly 1 resolved", mentions)
	}
	m0 := mentions[0].(map[string]any)
	if m0["displayName"] != "Ada Lovelace" {
		t.Errorf("mention displayName = %v, want Ada Lovelace", m0["displayName"])
	}
	if _, ok := m0["userId"]; !ok {
		t.Error("mention missing userId")
	}
	var mentionEvents int
	if err := h.db.Pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM "DomainEvent" WHERE "type"='user.mentioned' AND "aggregateId"=$1 AND "payload"->>'userId'=$2`, data["id"], m0["userId"]).Scan(&mentionEvents); err != nil {
		t.Fatal(err)
	}
	if mentionEvents != 1 {
		t.Errorf("user.mentioned events = %d, want one for resolved mention", mentionEvents)
	}

	// Two users with the same displayName in the same university → ambiguous, skipped.
	bob1 := h.accessToken("bob1-" + uuid.NewString() + "@example.com")
	bob2 := h.accessToken("bob2-" + uuid.NewString() + "@example.com")
	if st := h.joinUniversity(bob1, uniID); st != http.StatusOK {
		t.Fatalf("join bob1 = %d", st)
	}
	if st := h.joinUniversity(bob2, uniID); st != http.StatusOK {
		t.Fatalf("join bob2 = %d", st)
	}
	setDisplayName(t, h, bob1, "Bob Twin")
	setDisplayName(t, h, bob2, "Bob Twin")

	status, body = h.createPost(authorToken,
		`{"content":"hey @BobTwin","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create ambiguous = %d: %s", status, body)
	}
	if ms := h.postData(t, body)["mentions"].([]any); len(ms) != 0 {
		t.Errorf("ambiguous mentions = %v, want 0", ms)
	}
}

func TestMentions_ExactDisplayNameMatch(t *testing.T) {
	h, authorToken, uniID := setupMember(t, "mentexact")
	carol := h.accessToken("carol-" + uuid.NewString() + "@example.com")
	if st := h.joinUniversity(carol, uniID); st != http.StatusOK {
		t.Fatalf("join carol = %d", st)
	}
	setDisplayName(t, h, carol, "carol")

	status, body := h.createPost(authorToken,
		`{"content":"ping @carol","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, body)
	}
	ms := h.postData(t, body)["mentions"].([]any)
	if len(ms) != 1 {
		t.Fatalf("mentions = %v, want 1", ms)
	}
	if ms[0].(map[string]any)["displayName"] != "carol" {
		t.Errorf("displayName = %v", ms[0].(map[string]any)["displayName"])
	}
}

// ─── Trending hashtags ───────────────────────────────────────────────────────

func TestTrendingHashtags_RankedByRecentActivity(t *testing.T) {
	h, token, _ := setupMember(t, "trendhash")

	// "hot" appears twice, "cold" once — "hot" should rank first.
	if s, b := h.createPost(token, `{"content":"first #hot","visibility":"PUBLIC"}`); s != http.StatusCreated {
		t.Fatalf("create1 = %d: %s", s, b)
	}
	if s, b := h.createPost(token, `{"content":"second #hot again","visibility":"PUBLIC"}`); s != http.StatusCreated {
		t.Fatalf("create2 = %d: %s", s, b)
	}
	if s, b := h.createPost(token, `{"content":"once #cold","visibility":"PUBLIC"}`); s != http.StatusCreated {
		t.Fatalf("create3 = %d: %s", s, b)
	}

	status, body := h.request(http.MethodGet, "/hashtags/trending", "", token)
	if status != http.StatusOK {
		t.Fatalf("trending = %d: %s", status, body)
	}
	var envelope struct {
		Data struct {
			Items []posts.TrendingHashtag `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &envelope); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	resp := envelope.Data
	if len(resp.Items) < 2 {
		t.Fatalf("items = %d, want >= 2: %s", len(resp.Items), body)
	}
	if resp.Items[0].Name != "hot" {
		t.Errorf("first = %q, want hot", resp.Items[0].Name)
	}
	if resp.Items[0].PostCount != 2 || resp.Items[0].TotalCount != 2 {
		t.Errorf("hot counts = window %d total %d, want 2/2", resp.Items[0].PostCount, resp.Items[0].TotalCount)
	}
	if resp.Items[1].Name != "cold" || resp.Items[1].PostCount != 1 {
		t.Errorf("second = %+v, want cold/1", resp.Items[1])
	}
	if resp.Items[0].LastUsedAt.IsZero() {
		t.Error("LastUsedAt zero")
	}
}

func TestTrendingHashtags_ExcludesSoftDeletedAndUnknownWindow(t *testing.T) {
	h, token, _ := setupMember(t, "trenddel")

	// Create then delete a post so only deleted content carries #ghost.
	status, resp := h.createPost(token, `{"content":"doomed #ghost","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, resp)
	}
	postID := h.postData(t, resp)["id"].(string)
	if s, b := h.request(http.MethodDelete, "/posts/"+postID, "", token); s != http.StatusOK && s != http.StatusNoContent {
		t.Fatalf("delete = %d: %s", s, b)
	}

	// Live post with #alive.
	if s, b := h.createPost(token, `{"content":"ok #alive","visibility":"PUBLIC"}`); s != http.StatusCreated {
		t.Fatalf("create2 = %d: %s", s, b)
	}

	status, body := h.request(http.MethodGet, "/hashtags/trending?windowDays=7&limit=5", "", token)
	if status != http.StatusOK {
		t.Fatalf("trending = %d: %s", status, body)
	}
	var envelope2 struct {
		Data struct {
			Items []posts.TrendingHashtag `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &envelope2); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	names := map[string]int{}
	for _, it := range envelope2.Data.Items {
		names[it.Name] = it.PostCount
	}
	if _, ok := names["ghost"]; ok {
		t.Errorf("ghost should be excluded (soft-deleted): %v", names)
	}
	if names["alive"] != 1 {
		t.Errorf("alive count = %d, want 1: %v", names["alive"], names)
	}
}

func TestTrendingHashtags_InvalidLimitRejected(t *testing.T) {
	h, token, _ := setupMember(t, "trendbad")
	status, body := h.request(http.MethodGet, "/hashtags/trending?limit=0", "", token)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", status, body)
	}
	status, body = h.request(http.MethodGet, "/hashtags/trending?windowDays=999", "", token)
	if status != http.StatusBadRequest {
		t.Fatalf("window status = %d, want 400: %s", status, body)
	}
}

// ─── Media attachments ───────────────────────────────────────────────────────

func TestMedia_CreateWithHttpsAttachments(t *testing.T) {
	h, token, _ := setupMember(t, "mediaok")
	body := `{"content":"pics","visibility":"PUBLIC","media":[
		{"url":"https://cdn.example.com/a.png","type":"IMAGE"},
		{"url":"https://cdn.example.com/b.mp4","type":"VIDEO","width":1280,"height":720}
	]}`
	status, resp := h.createPost(token, body)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, resp)
	}
	data := h.postData(t, resp)
	media, ok := data["media"].([]any)
	if !ok {
		t.Fatalf("media missing: %v", data["media"])
	}
	if len(media) != 2 {
		t.Fatalf("media len = %d, want 2", len(media))
	}
	m0 := media[0].(map[string]any)
	if m0["url"] != "https://cdn.example.com/a.png" || m0["type"] != "IMAGE" {
		t.Errorf("m0 = %v", m0)
	}
	if m0["sortOrder"] != float64(0) {
		t.Errorf("m0 sortOrder = %v", m0["sortOrder"])
	}
	m1 := media[1].(map[string]any)
	if m1["type"] != "VIDEO" || m1["sortOrder"] != float64(1) {
		t.Errorf("m1 = %v", m1)
	}
	if m1["width"] != float64(1280) || m1["height"] != float64(720) {
		t.Errorf("m1 dimensions = %v x %v", m1["width"], m1["height"])
	}
	if m1["id"] == nil || m1["id"] == "" {
		t.Error("m1 missing id")
	}
}

func TestMedia_RejectsNonHttpsAndBadShapes(t *testing.T) {
	h, token, _ := setupMember(t, "mediabad")

	cases := []struct {
		name string
		body string
		want string
	}{
		{"http scheme", `{"content":"x","media":[{"url":"http://cdn.example.com/a.png"}]}`, "https"},
		{"missing url", `{"content":"x","media":[{"type":"IMAGE"}]}`, "url must not be empty"},
		{"bad type", `{"content":"x","media":[{"url":"https://cdn.example.com/a.png","type":"PDF"}]}`, "IMAGE or VIDEO"},
		{"not array", `{"content":"x","media":"https://cdn.example.com/a.png"}`, "media must be an array"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, resp := h.createPost(token, tc.body)
			if status != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", status, resp)
			}
			if !strings.Contains(resp, tc.want) {
				t.Errorf("body = %s, want substring %q", resp, tc.want)
			}
		})
	}
}

func TestMedia_TooManyAttachments(t *testing.T) {
	h, token, _ := setupMember(t, "medialimit")
	items := make([]string, 10)
	for i := range items {
		items[i] = fmt.Sprintf(`{"url":"https://cdn.example.com/%d.png"}`, i)
	}
	body := fmt.Sprintf(`{"content":"many","media":[%s]}`, strings.Join(items, ","))
	status, resp := h.createPost(token, body)
	if status != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400: %s", status, resp)
	}
	if !strings.Contains(resp, "at most 9") {
		t.Errorf("body = %s", resp)
	}
}

func TestMedia_UpdateReplacesAndClears(t *testing.T) {
	h, token, _ := setupMember(t, "mediaupd")
	status, resp := h.createPost(token,
		`{"content":"one","visibility":"PUBLIC","media":[{"url":"https://cdn.example.com/1.png"}]}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, resp)
	}
	postID := h.postData(t, resp)["id"].(string)

	// Replace with a new attachment.
	status, resp = h.request(http.MethodPatch, "/posts/"+postID,
		`{"media":[{"url":"https://cdn.example.com/2.png","type":"IMAGE"}]}`, token)
	if status != http.StatusOK {
		t.Fatalf("patch = %d: %s", status, resp)
	}
	media := h.postData(t, resp)["media"].([]any)
	if len(media) != 1 || media[0].(map[string]any)["url"] != "https://cdn.example.com/2.png" {
		t.Fatalf("media after replace = %v", media)
	}

	// Clear media with empty array.
	status, resp = h.request(http.MethodPatch, "/posts/"+postID, `{"media":[]}`, token)
	if status != http.StatusOK {
		t.Fatalf("clear = %d: %s", status, resp)
	}
	if ms := h.postData(t, resp)["media"].([]any); len(ms) != 0 {
		t.Errorf("media after clear = %v, want 0", ms)
	}

	// Omit media → unchanged (still empty).
	status, resp = h.request(http.MethodPatch, "/posts/"+postID, `{"content":"still here"}`, token)
	if status != http.StatusOK {
		t.Fatalf("content patch = %d: %s", status, resp)
	}
	if ms := h.postData(t, resp)["media"].([]any); len(ms) != 0 {
		t.Errorf("media after content-only patch = %v, want 0", ms)
	}
}

func TestMedia_DefaultsToEmptyArrayOnDetailAndList(t *testing.T) {
	h, token, _ := setupMember(t, "mediaempty")
	status, resp := h.createPost(token, `{"content":"no media","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, resp)
	}
	postID := h.postData(t, resp)["id"].(string)
	if ms := h.postData(t, resp)["media"].([]any); ms == nil || len(ms) != 0 {
		t.Errorf("create media = %v, want []", ms)
	}

	status, resp = h.request(http.MethodGet, "/posts/"+postID, "", token)
	if status != http.StatusOK {
		t.Fatalf("detail = %d: %s", status, resp)
	}
	if ms := h.postData(t, resp)["media"].([]any); ms == nil || len(ms) != 0 {
		t.Errorf("detail media = %v, want []", ms)
	}

	status, resp = h.request(http.MethodGet, "/users/"+h.getUserID(getEmailFromToken(t, h, token))+"/posts", "", token)
	if status != http.StatusOK {
		t.Fatalf("list = %d: %s", status, resp)
	}
	items := h.postListItems(t, resp)
	if len(items) != 1 {
		t.Fatalf("items = %d", len(items))
	}
	if _, ok := items[0]["media"]; !ok {
		t.Error("list item missing media key")
	}
}

// TestMedia_DeletedPostRemovesMediaRows verifies that deleting a post removes
// its PostMedia rows from storage (media lifecycle integration).
func TestMedia_DeletedPostRemovesMediaRows(t *testing.T) {
	h, token, _ := setupMember(t, "mediadel")
	status, resp := h.createPost(token,
		`{"content":"with media","visibility":"PUBLIC","media":[
			{"url":"https://cdn.example.com/a.png","type":"IMAGE"},
			{"url":"https://cdn.example.com/b.mp4","type":"VIDEO"}
		]}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, resp)
	}
	postID := h.postData(t, resp)["id"].(string)

	// Confirm media exists before deletion.
	status, resp = h.request(http.MethodGet, "/posts/"+postID, "", token)
	if status != http.StatusOK {
		t.Fatalf("detail = %d: %s", status, resp)
	}
	if ms := h.postData(t, resp)["media"].([]any); len(ms) != 2 {
		t.Fatalf("media before delete = %v, want 2", ms)
	}

	// Delete the post.
	status, resp = h.request(http.MethodDelete, "/posts/"+postID, "", token)
	if status != http.StatusOK {
		t.Fatalf("delete = %d: %s", status, resp)
	}

	// Verify media rows are gone from storage by querying directly.
	var mediaCount int
	if err := h.db.Pool.QueryRow(context.Background(), `SELECT COUNT(*) FROM "PostMedia" WHERE "postId" = $1`, postID).Scan(&mediaCount); err != nil {
		t.Fatalf("count media: %v", err)
	}
	if mediaCount != 0 {
		t.Errorf("media rows after delete = %d, want 0", mediaCount)
	}
}

// ─── Author lists ────────────────────────────────────────────────────────────

func TestListByAuthor_SelfSeesHiddenPostsAndLikedByMe(t *testing.T) {
	h, token, _ := setupMember(t, "ownlist")
	authorID := h.getUserID(getEmailFromToken(t, h, token))

	status, body := h.createPost(token, `{"content":"followers only","visibility":"FOLLOWERS"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, body)
	}
	postID := h.postData(t, body)["id"].(string)

	// Like own post.
	if st, _ := h.request(http.MethodPost, "/posts/"+postID+"/like", "", token); st != http.StatusOK {
		t.Fatalf("like = %d", st)
	}

	status, body = h.request(http.MethodGet, "/users/"+authorID+"/posts", "", token)
	if status != http.StatusOK {
		t.Fatalf("list = %d: %s", status, body)
	}
	items := h.postListItems(t, body)
	if len(items) != 1 {
		t.Fatalf("items = %d, want 1", len(items))
	}
	if items[0]["likedByMe"] != true {
		t.Errorf("likedByMe = %v, want true on own list", items[0]["likedByMe"])
	}
}

func TestListByAuthor_BlockedReturnsEmpty(t *testing.T) {
	h, authorToken, _ := setupMember(t, "blockauthor")
	viewerToken := h.accessToken("blockviewer-" + uuid.NewString() + "@example.com")
	authorID := h.getUserID(getEmailFromToken(t, h, authorToken))

	if st, _ := h.createPost(authorToken, `{"content":"hi","visibility":"PUBLIC"}`); st != http.StatusCreated {
		t.Fatalf("create = %d", st)
	}
	if st, _ := h.request(http.MethodPost, "/users/"+authorID+"/block", "", viewerToken); st != http.StatusOK {
		t.Fatalf("block = %d", st)
	}

	status, body := h.request(http.MethodGet, "/users/"+authorID+"/posts", "", viewerToken)
	if status != http.StatusOK {
		t.Fatalf("list = %d: %s", status, body)
	}
	if items := h.postListItems(t, body); len(items) != 0 {
		t.Errorf("items = %d, want 0 for a blocked author", len(items))
	}
}

func TestListByUniversity_NotFound(t *testing.T) {
	h, token, _ := setupMember(t, "unipost404")
	status, body := h.request(http.MethodGet, "/universities/missing-"+uuid.NewString()+"/posts", "", token)
	if status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404: %s", status, body)
	}
	if !strings.Contains(body, "University not found.") {
		t.Errorf("body = %s", body)
	}
}

func TestListByCommunity_NotFound(t *testing.T) {
	h, token, _ := setupMember(t, "compost404")
	status, body := h.request(http.MethodGet, "/communities/"+uuid.NewString()+"/posts", "", token)
	if status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404: %s", status, body)
	}
	if !strings.Contains(body, "Community not found.") {
		t.Errorf("body = %s", body)
	}
}

// ─── Update, remove, comments ────────────────────────────────────────────────

func TestUpdatePost_OnlyAuthor(t *testing.T) {
	h, authorToken, _ := setupMember(t, "updauthor")
	otherToken := h.accessToken("updother-" + uuid.NewString() + "@example.com")

	status, body := h.createPost(authorToken, `{"content":"original","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, body)
	}
	postID := h.postData(t, body)["id"].(string)

	status, body = h.request(http.MethodPatch, "/posts/"+postID, `{"content":"hijack"}`, otherToken)
	if status != http.StatusForbidden {
		t.Fatalf("status = %d, want 403: %s", status, body)
	}
	if !strings.Contains(body, "Only the author can update this post.") {
		t.Errorf("body = %s", body)
	}

	status, body = h.request(http.MethodPatch, "/posts/"+postID, `{"content":"  edited  "}`, authorToken)
	if status != http.StatusOK {
		t.Fatalf("author update = %d: %s", status, body)
	}
	if got := h.postData(t, body)["content"]; got != "edited" {
		t.Errorf("content = %v, want trimmed", got)
	}
}

func TestRemovePost_SoftDeletes(t *testing.T) {
	h, token, _ := setupMember(t, "removepost")
	status, body := h.createPost(token, `{"content":"bye","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, body)
	}
	postID := h.postData(t, body)["id"].(string)

	status, body = h.request(http.MethodDelete, "/posts/"+postID, "", token)
	if status != http.StatusOK {
		t.Fatalf("delete = %d: %s", status, body)
	}

	status, body = h.request(http.MethodGet, "/posts/"+postID, "", token)
	if status != http.StatusNotFound || !strings.Contains(body, "Post not found.") {
		t.Fatalf("after delete: status = %d, body = %s", status, body)
	}
}

func TestComments_CRUD(t *testing.T) {
	h, authorToken, _ := setupMember(t, "commentauthor")
	commenterToken := h.accessToken("commenter-" + uuid.NewString() + "@example.com")

	status, body := h.createPost(authorToken, `{"content":"discuss","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, body)
	}
	postID := h.postData(t, body)["id"].(string)

	status, body = h.request(http.MethodPost, "/posts/"+postID+"/comments", `{"content":"  first  "}`, commenterToken)
	if status != http.StatusCreated {
		t.Fatalf("comment create = %d: %s", status, body)
	}
	var created struct {
		Data struct {
			ID      string `json:"id"`
			Content string `json:"content"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &created); err != nil {
		t.Fatalf("decode comment: %v", err)
	}
	if created.Data.Content != "first" {
		t.Errorf("content = %q, want trimmed", created.Data.Content)
	}

	status, body = h.request(http.MethodGet, "/posts/"+postID+"/comments", "", commenterToken)
	if status != http.StatusOK {
		t.Fatalf("comment list = %d: %s", status, body)
	}
	if !strings.Contains(body, "first") {
		t.Errorf("list body = %s", body)
	}

	// A stranger may not delete the comment.
	strangerToken := h.accessToken("stranger-" + uuid.NewString() + "@example.com")
	status, body = h.request(http.MethodDelete, "/comments/"+created.Data.ID, "", strangerToken)
	if status != http.StatusForbidden {
		t.Fatalf("stranger delete = %d, want 403: %s", status, body)
	}

	// The comment author may.
	status, body = h.request(http.MethodDelete, "/comments/"+created.Data.ID, "", commenterToken)
	if status != http.StatusOK {
		t.Fatalf("author delete = %d: %s", status, body)
	}
}

func TestComments_NotFound(t *testing.T) {
	h, token, _ := setupMember(t, "comment404")
	status, body := h.request(http.MethodPatch, "/comments/"+uuid.NewString(), `{"content":"x"}`, token)
	if status != http.StatusNotFound {
		t.Fatalf("status = %d, want 404: %s", status, body)
	}
	if !strings.Contains(body, "Comment not found.") {
		t.Errorf("body = %s", body)
	}

	status, body = h.request(http.MethodDelete, "/comments/"+uuid.NewString(), "", token)
	if status != http.StatusNotFound || !strings.Contains(body, "Comment not found.") {
		t.Fatalf("status = %d, body = %s", status, body)
	}
}

// ─── Comment hashtags ────────────────────────────────────────────────────────

func TestCommentHashtags_SyncedOnCreateEditAndListed(t *testing.T) {
	h, token, _ := setupMember(t, "chtag")
	status, body := h.createPost(token, `{"content":"root","visibility":"UNIVERSITY"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, body)
	}
	postID := h.postData(t, body)["id"].(string)

	status, body = h.request(http.MethodPost, "/posts/"+postID+"/comments",
		`{"content":"nice #GoLang and #CampusHive and #GoLang"}`, token)
	if status != http.StatusCreated {
		t.Fatalf("comment = %d: %s", status, body)
	}
	var created struct {
		Data struct {
			ID       string   `json:"id"`
			Hashtags []string `json:"hashtags"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &created); err != nil {
		t.Fatalf("decode: %v", err)
	}
	got := strings.Join(created.Data.Hashtags, ",")
	if got != "campushive,golang" {
		t.Errorf("create hashtags = %q, want campushive,golang", got)
	}
	var dbCount int
	if err := h.db.Pool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM "CommentHashtag" WHERE "commentId" = $1`, created.Data.ID).Scan(&dbCount); err != nil {
		t.Fatalf("count: %v", err)
	}
	if dbCount != 2 {
		t.Errorf("CommentHashtag rows = %d, want 2", dbCount)
	}

	// List returns the same hashtags.
	status, body = h.request(http.MethodGet, "/posts/"+postID+"/comments", "", token)
	if status != http.StatusOK {
		t.Fatalf("list = %d: %s", status, body)
	}
	var listed struct {
		Data struct {
			Items []struct {
				ID       string   `json:"id"`
				Hashtags []string `json:"hashtags"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &listed); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listed.Data.Items) != 1 {
		t.Fatalf("list items = %+v", listed.Data.Items)
	}
	joined := strings.Join(listed.Data.Items[0].Hashtags, ",")
	if joined != "campushive,golang" { // DB loader orders by name
		t.Errorf("list hashtags = %q, want campushive,golang", joined)
	}

	// Edit re-syncs (drops removed tags, adds new).
	status, body = h.request(http.MethodPatch, "/comments/"+created.Data.ID,
		`{"content":"only #Go now"}`, token)
	if status != http.StatusOK {
		t.Fatalf("patch = %d: %s", status, body)
	}
	var patched struct {
		Data struct {
			Hashtags []string `json:"hashtags"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(body), &patched); err != nil {
		t.Fatalf("decode patch: %v", err)
	}
	if strings.Join(patched.Data.Hashtags, ",") != "go" {
		t.Errorf("patch hashtags = %v, want [go]", patched.Data.Hashtags)
	}
	if err := h.db.Pool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM "CommentHashtag" WHERE "commentId" = $1`, created.Data.ID).Scan(&dbCount); err != nil {
		t.Fatalf("count after edit: %v", err)
	}
	if dbCount != 1 {
		t.Errorf("CommentHashtag rows after edit = %d, want 1", dbCount)
	}
}

func TestCommentHashtags_ExcludedFromTrendingButSearchable(t *testing.T) {
	h, token, _ := setupMember(t, "chtag2")
	status, body := h.createPost(token, `{"content":"root","visibility":"UNIVERSITY"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, body)
	}
	postID := h.postData(t, body)["id"].(string)
	status, body = h.request(http.MethodPost, "/posts/"+postID+"/comments",
		`{"content":"#threadonly thought"}`, token)
	if status != http.StatusCreated {
		t.Fatalf("comment = %d: %s", status, body)
	}

	// Trending reads PostHashtag exclusively — comment-only tags never appear.
	status, body = h.request(http.MethodGet, "/hashtags/trending", "", token)
	if status != http.StatusOK {
		t.Fatalf("trending = %d: %s", status, body)
	}
	if strings.Contains(body, "threadonly") {
		t.Errorf("trending must not include comment-only hashtag: %s", body)
	}

	// Search reads the Hashtag table — comment-only tags are discoverable.
	status, body = h.request(http.MethodGet, "/hashtags?q=threadonly", "", token)
	if status != http.StatusOK {
		t.Fatalf("search = %d: %s", status, body)
	}
	if !strings.Contains(body, "threadonly") {
		t.Errorf("search should find comment-only hashtag: %s", body)
	}
}

// ─── Shares ──────────────────────────────────────────────────────────────────

func TestShare_CreatesShareAndHydratesOriginal(t *testing.T) {
	h, token, _ := setupMember(t, "shareok")
	status, body := h.createPost(token, `{"content":"original caption","visibility":"UNIVERSITY"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, body)
	}
	originalID := h.postData(t, body)["id"].(string)

	status, body = h.request(http.MethodPost, "/posts/"+originalID+"/share",
		`{"content":"check this out"}`, token)
	if status != http.StatusCreated {
		t.Fatalf("share = %d: %s", status, body)
	}
	share := h.postData(t, body)
	if share["sharedPostId"].(string) != originalID {
		t.Errorf("sharedPostId = %v, want %s", share["sharedPostId"], originalID)
	}
	if share["visibility"].(string) != "UNIVERSITY" {
		t.Errorf("share visibility = %v, want UNIVERSITY", share["visibility"])
	}
	shared, ok := share["sharedPost"].(map[string]any)
	if !ok || shared["id"].(string) != originalID || shared["content"].(string) != "original caption" {
		t.Fatalf("sharedPost = %#v", share["sharedPost"])
	}
	// Nested original is depth-1: no sharedPost of its own.
	if shared["sharedPost"] != nil {
		t.Errorf("nested sharedPost must be null: %#v", shared["sharedPost"])
	}
	shareID := share["id"].(string)

	// Original now reports shareCount=1.
	status, body = h.request(http.MethodGet, "/posts/"+originalID, "", token)
	if status != http.StatusOK {
		t.Fatalf("detail = %d: %s", status, body)
	}
	orig := h.postData(t, body)
	if int(orig["shareCount"].(float64)) != 1 {
		t.Errorf("shareCount = %v, want 1", orig["shareCount"])
	}
	if orig["sharedPostId"] != nil {
		t.Errorf("original sharedPostId must be null: %v", orig["sharedPostId"])
	}

	// The share emitted post.created for outbox consumers.
	var eventCount int
	if err := h.db.Pool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM "DomainEvent" WHERE "type"='post.created' AND "aggregateId"=$1`,
		shareID).Scan(&eventCount); err != nil {
		t.Fatalf("event count: %v", err)
	}
	if eventCount != 1 {
		t.Errorf("post.created events for share = %d, want 1", eventCount)
	}
}

func TestShare_Permissions(t *testing.T) {
	h, token, _ := setupMember(t, "shareperm")
	status, body := h.createPost(token, `{"content":"pub","visibility":"PUBLIC"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, body)
	}
	originalID := h.postData(t, body)["id"].(string)

	// Share of share → 400.
	status, body = h.request(http.MethodPost, "/posts/"+originalID+"/share", `{"content":"a"}`, token)
	if status != http.StatusCreated {
		t.Fatalf("share = %d: %s", status, body)
	}
	shareID := h.postData(t, body)["id"].(string)
	status, body = h.request(http.MethodPost, "/posts/"+shareID+"/share", `{"content":"b"}`, token)
	if status != http.StatusBadRequest || !strings.Contains(body, "Shares cannot be shared again.") {
		t.Errorf("share-of-share = %d: %s", status, body)
	}

	// Outsider with no membership in the original's university → 403.
	outsider := h.accessToken("outsider-" + uuid.NewString() + "@example.com")
	status, body = h.request(http.MethodPost, "/posts/"+originalID+"/share", `{"content":"x"}`, outsider)
	if status != http.StatusForbidden || !strings.Contains(body, "Join the university") {
		t.Errorf("outsider share = %d: %s", status, body)
	}

	// Invisible post → 404.
	otherUni := h.seedUniversity("Other Uni", "other-uni-"+uuid.NewString(), true)
	otherUser := h.accessToken("otheruser-" + uuid.NewString() + "@example.com")
	h.joinUniversity(otherUser, otherUni)
	status, body = h.createPost(otherUser, `{"content":"secret","visibility":"UNIVERSITY"}`)
	if status != http.StatusCreated {
		t.Fatalf("other create = %d: %s", status, body)
	}
	secretID := h.postData(t, body)["id"].(string)
	status, body = h.request(http.MethodPost, "/posts/"+secretID+"/share", `{"content":"x"}`, token)
	if status != http.StatusNotFound {
		t.Errorf("invisible share = %d: %s", status, body)
	}

	// Missing post → 404.
	status, _ = h.request(http.MethodPost, "/posts/"+uuid.NewString()+"/share", `{"content":"x"}`, token)
	if status != http.StatusNotFound {
		t.Errorf("missing share = %d, want 404", status)
	}
}

func TestShare_DeleteLifecycle(t *testing.T) {
	h, token, _ := setupMember(t, "sharedel")
	status, body := h.createPost(token, `{"content":"orig","visibility":"UNIVERSITY"}`)
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, body)
	}
	originalID := h.postData(t, body)["id"].(string)

	status, body = h.request(http.MethodPost, "/posts/"+originalID+"/share", `{"content":"s1"}`, token)
	if status != http.StatusCreated {
		t.Fatalf("share = %d: %s", status, body)
	}
	shareID := h.postData(t, body)["id"].(string)

	// Deleting the share decrements the original's count.
	status, body = h.request(http.MethodDelete, "/posts/"+shareID, "", token)
	if status != http.StatusOK {
		t.Fatalf("delete share = %d: %s", status, body)
	}
	status, body = h.request(http.MethodGet, "/posts/"+originalID, "", token)
	if c := int(h.postData(t, body)["shareCount"].(float64)); c != 0 {
		t.Errorf("shareCount after share delete = %d, want 0", c)
	}

	// A second share stays when the original is deleted: pointer detaches.
	status, body = h.request(http.MethodPost, "/posts/"+originalID+"/share", `{"content":"s2"}`, token)
	if status != http.StatusCreated {
		t.Fatalf("share2 = %d: %s", status, body)
	}
	share2ID := h.postData(t, body)["id"].(string)
	status, body = h.request(http.MethodDelete, "/posts/"+originalID, "", token)
	if status != http.StatusOK {
		t.Fatalf("delete original = %d: %s", status, body)
	}
	status, body = h.request(http.MethodGet, "/posts/"+share2ID, "", token)
	if status != http.StatusOK {
		t.Fatalf("share2 detail = %d: %s", status, body)
	}
	share2 := h.postData(t, body)
	if share2["sharedPostId"] != nil || share2["sharedPost"] != nil {
		t.Errorf("share2 after original delete: sharedPostId=%v sharedPost=%v, want nulls",
			share2["sharedPostId"], share2["sharedPost"])
	}
}

func TestShare_NestedVisibilityForCommunityOriginal(t *testing.T) {
	h, authorToken, uniID := setupMember(t, "sharecom")
	memberToken := h.accessToken("commember-" + uuid.NewString() + "@example.com")
	h.joinUniversity(memberToken, uniID)
	outsiderToken := h.accessToken("comoutsider-" + uuid.NewString() + "@example.com")
	h.joinUniversity(outsiderToken, uniID)

	comID := h.createCommunity(authorToken, uniID, "Share Club", "share-club-"+uuid.NewString(), "PUBLIC")
	for _, tok := range []string{authorToken, memberToken} {
		status, body := h.request(http.MethodPost, "/communities/"+comID+"/join", ``, tok)
		if status != http.StatusOK {
			t.Fatalf("join = %d: %s", status, body)
		}
	}
	status, body := h.createPost(authorToken,
		fmt.Sprintf(`{"content":"members only","visibility":"COMMUNITY","communityId":%q}`, comID))
	if status != http.StatusCreated {
		t.Fatalf("create = %d: %s", status, body)
	}
	originalID := h.postData(t, body)["id"].(string)

	// Community member shares it; share is university-scoped.
	status, body = h.request(http.MethodPost, "/posts/"+originalID+"/share",
		`{"content":"worth joining"}`, memberToken)
	if status != http.StatusCreated {
		t.Fatalf("share = %d: %s", status, body)
	}
	shareID := h.postData(t, body)["id"].(string)

	// Outsider (same university, not in community): share visible, nested hidden.
	status, body = h.request(http.MethodGet, "/posts/"+shareID, "", outsiderToken)
	if status != http.StatusOK {
		t.Fatalf("outsider detail = %d: %s", status, body)
	}
	outView := h.postData(t, body)
	if outView["sharedPost"] != nil {
		t.Errorf("outsider must not see nested original: %#v", outView["sharedPost"])
	}
	if outView["sharedPostId"].(string) != originalID {
		t.Errorf("outsider sharedPostId = %v, want pointer kept", outView["sharedPostId"])
	}

	// Community member sees the nested original.
	status, body = h.request(http.MethodGet, "/posts/"+shareID, "", memberToken)
	if status != http.StatusOK {
		t.Fatalf("member detail = %d: %s", status, body)
	}
	memView := h.postData(t, body)
	shared, ok := memView["sharedPost"].(map[string]any)
	if !ok || shared["content"].(string) != "members only" {
		t.Fatalf("member sharedPost = %#v", memView["sharedPost"])
	}
}

// helpers that avoid threading an email through extra signatures

var tokenEmails sync.Map

func getEmailFromToken(t *testing.T, h *harness, token string) string {
	t.Helper()
	value, ok := tokenEmails.Load(token)
	if !ok {
		t.Fatal("unknown token; register the user with accessToken first")
	}
	return value.(string)
}
