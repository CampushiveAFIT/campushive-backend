package media_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"campus-hive/backend-go/internal/auth"
	"campus-hive/backend-go/internal/httpserver"
	"campus-hive/backend-go/internal/media"
	"campus-hive/backend-go/internal/routes"
	"campus-hive/backend-go/internal/testutil"

	"github.com/google/uuid"
)

type apiEnvelope struct {
	Success bool            `json:"success"`
	Data    json.RawMessage `json:"data"`
	Error   struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func decodeEnvelope(t *testing.T, response *http.Response) apiEnvelope {
	t.Helper()
	defer response.Body.Close()
	var envelope apiEnvelope
	if err := json.NewDecoder(response.Body).Decode(&envelope); err != nil {
		t.Fatalf("decode API envelope: %v", err)
	}
	return envelope
}

func TestMediaHTTPAvatarAndPostImageFlow(t *testing.T) {
	env := newMediaEnv(t)
	cfg := testutil.TestConfig(t)
	cfg.Media = env.cfg
	cfg.MaxBodyBytes = 2 << 20
	logger := testutil.TestLogger(t)
	server := httpserver.New(httpserver.Options{
		Config:         cfg,
		Logger:         logger,
		DB:             env.db,
		MediaStorage:   env.local,
		RegisterRoutes: routes.Register,
	})
	httpServer := httptest.NewServer(server.Router())
	t.Cleanup(httpServer.Close)

	userID := createUser(t, env.db)
	tokens := auth.NewTokenService(cfg.JWT)
	accessToken, err := tokens.SignAccessToken(userID, "STUDENT")
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	doJSON := func(method, path, token string, body any) (*http.Response, []byte) {
		t.Helper()
		var reader io.Reader
		if body != nil {
			encoded, err := json.Marshal(body)
			if err != nil {
				t.Fatalf("encode request: %v", err)
			}
			reader = bytes.NewReader(encoded)
		}
		request, err := http.NewRequest(method, httpServer.URL+path, reader)
		if err != nil {
			t.Fatalf("new request: %v", err)
		}
		if body != nil {
			request.Header.Set("Content-Type", "application/json")
		}
		if token != "" {
			request.Header.Set("Authorization", "Bearer "+token)
		}
		response, err := http.DefaultClient.Do(request)
		if err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
		payload, _ := io.ReadAll(response.Body)
		_ = response.Body.Close()
		response.Body = io.NopCloser(bytes.NewReader(payload))
		return response, payload
	}
	decodeData := func(payload []byte) apiEnvelope {
		t.Helper()
		var envelope apiEnvelope
		if err := json.Unmarshal(payload, &envelope); err != nil {
			t.Fatalf("decode response %s: %v", payload, err)
		}
		return envelope
	}

	unauthorized, _ := doJSON(http.MethodPost, "/api/v1/users/me/avatar-upload", "", map[string]any{
		"contentType": "image/png", "sizeBytes": 100,
	})
	if unauthorized.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthorized grant status = %d, want 401", unauthorized.StatusCode)
	}

	avatarData := imageBytes(t, 96, 48)
	response, payload := doJSON(http.MethodPost, "/api/v1/users/me/avatar-upload", accessToken, map[string]any{
		"contentType": "image/png",
		"sizeBytes":   len(avatarData),
	})
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("avatar grant status = %d body=%s", response.StatusCode, payload)
	}
	var grant media.GrantView
	if err := json.Unmarshal(decodeData(payload).Data, &grant); err != nil {
		t.Fatalf("decode grant: %v", err)
	}
	if grant.Purpose != "AVATAR" || grant.Method != http.MethodPut || grant.UploadURL == "" || grant.MaxBytes != int64(len(avatarData)) {
		t.Fatalf("grant = %+v", grant)
	}
	if !strings.HasPrefix(grant.UploadURL, httpServer.URL+"/api/v1/media-storage/") {
		t.Fatalf("grant URL = %q, want request host based URL", grant.UploadURL)
	}
	putRequest, err := http.NewRequest(http.MethodPut, grant.UploadURL, bytes.NewReader(avatarData))
	if err != nil {
		t.Fatalf("new PUT: %v", err)
	}
	putRequest.Header.Set("Content-Type", "image/png")
	putResponse, err := http.DefaultClient.Do(putRequest)
	if err != nil {
		t.Fatalf("PUT media: %v", err)
	}
	putBody, _ := io.ReadAll(putResponse.Body)
	_ = putResponse.Body.Close()
	if putResponse.StatusCode != http.StatusOK {
		t.Fatalf("PUT status = %d body=%s", putResponse.StatusCode, putBody)
	}

	response, payload = doJSON(http.MethodPost, "/api/v1/users/me/avatar-upload/complete", accessToken, map[string]any{
		"uploadId": grant.UploadID,
	})
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("complete status = %d body=%s", response.StatusCode, payload)
	}
	processor := media.NewProcessor(env.db, env.local, env.cfg, logger)
	env.drainProcessor(processor)

	response, payload = doJSON(http.MethodGet, "/api/v1/users/me/avatar-upload/"+grant.UploadID, accessToken, nil)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("get upload status = %d body=%s", response.StatusCode, payload)
	}
	var ready media.UploadView
	if err := json.Unmarshal(decodeData(payload).Data, &ready); err != nil {
		t.Fatalf("decode ready upload: %v", err)
	}
	if ready.Status != "READY" || ready.URL == "" || ready.ThumbnailURL == "" || ready.Width == nil || *ready.Width != 96 {
		t.Fatalf("ready upload = %+v", ready)
	}

	// Public serving must use the transformed object's actual size/content type.
	publicURL := httpServer.URL + "/api/v1/media-files/" + keyFromURL(t, ready.URL)
	publicResponse, err := http.Get(publicURL)
	if err != nil {
		t.Fatalf("GET public output: %v", err)
	}
	publicBody, _ := io.ReadAll(publicResponse.Body)
	_ = publicResponse.Body.Close()
	if publicResponse.StatusCode != http.StatusOK {
		t.Fatalf("public output status = %d body=%s", publicResponse.StatusCode, publicBody)
	}
	if publicResponse.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("public output content-type = %q, want image/jpeg", publicResponse.Header.Get("Content-Type"))
	}
	if publicResponse.ContentLength != int64(len(publicBody)) || publicResponse.Header.Get("Content-Length") == "" {
		t.Fatalf("public output Content-Length header=%q actual=%d", publicResponse.Header.Get("Content-Length"), len(publicBody))
	}
	if publicResponse.Header.Get("X-Content-Type-Options") != "nosniff" ||
		publicResponse.Header.Get("Cache-Control") != "public, max-age=60" {
		t.Fatalf("public output security headers = %v", publicResponse.Header)
	}

	response, payload = doJSON(http.MethodPatch, "/api/v1/users/me", accessToken, map[string]any{
		"avatarMediaId": grant.UploadID,
	})
	if response.StatusCode != http.StatusOK {
		t.Fatalf("attach avatar status = %d body=%s", response.StatusCode, payload)
	}
	var updated struct {
		AvatarURL     *string `json:"avatarUrl"`
		AvatarMediaID *string `json:"avatarMediaId"`
	}
	if err := json.Unmarshal(decodeData(payload).Data, &updated); err != nil {
		t.Fatalf("decode updated profile: %v", err)
	}
	if updated.AvatarMediaID == nil || *updated.AvatarMediaID != grant.UploadID || updated.AvatarURL == nil || *updated.AvatarURL != ready.URL {
		t.Fatalf("updated profile = %+v, want avatar URL %q", updated, ready.URL)
	}

	// Generic post-image upload flow uses /media/uploads.
	postData := imageBytes(t, 50, 30)
	response, payload = doJSON(http.MethodPost, "/api/v1/media/uploads", accessToken, map[string]any{
		"purpose":     "POST_IMAGE",
		"contentType": "image/jpeg",
		"sizeBytes":   len(postData),
	})
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("post image grant status = %d body=%s", response.StatusCode, payload)
	}
	var postGrant media.GrantView
	if err := json.Unmarshal(decodeData(payload).Data, &postGrant); err != nil {
		t.Fatalf("decode post grant: %v", err)
	}
	// Deliberately send PNG bytes for a declared JPEG to verify content verification over HTTP.
	putRequest, _ = http.NewRequest(http.MethodPut, postGrant.UploadURL, bytes.NewReader(postData))
	putRequest.Header.Set("Content-Type", "image/jpeg")
	putResponse, err = http.DefaultClient.Do(putRequest)
	if err != nil {
		t.Fatalf("PUT mismatched post image: %v", err)
	}
	_ = putResponse.Body.Close()
	if putResponse.StatusCode != http.StatusOK {
		t.Fatalf("PUT mismatched post image status = %d", putResponse.StatusCode)
	}
	response, payload = doJSON(http.MethodPost, "/api/v1/media/uploads/"+postGrant.UploadID+"/complete", accessToken, nil)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("mismatched complete status = %d body=%s", response.StatusCode, payload)
	}
	if decodeData(payload).Error.Code != "VALIDATION_ERROR" {
		t.Fatalf("mismatch error envelope = %s", payload)
	}

	// A user needs an active university membership to create a post.
	uniID := uuid.NewString()
	if _, err := env.db.Pool.Exec(context.Background(), `
		INSERT INTO "University" ("id","name","slug","isActive","createdAt","updatedAt")
		VALUES ($1,'Test University',$2,true,now(),now())`, uniID, "test-"+uniID[:8]); err != nil {
		t.Fatalf("seed university: %v", err)
	}
	if _, err := env.db.Pool.Exec(context.Background(), `
		INSERT INTO "UniversityMembership" ("id","userId","universityId","status","createdAt","updatedAt")
		VALUES ($1,$2,$3,'ACTIVE',now(),now())`, uuid.NewString(), userID, uniID); err != nil {
		t.Fatalf("seed membership: %v", err)
	}

	validPostData := imageBytes(t, 72, 36)
	response, payload = doJSON(http.MethodPost, "/api/v1/media/uploads", accessToken, map[string]any{
		"purpose":     "POST_IMAGE",
		"contentType": "image/png",
		"sizeBytes":   len(validPostData),
	})
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("valid post grant status = %d body=%s", response.StatusCode, payload)
	}
	var validGrant media.GrantView
	if err := json.Unmarshal(decodeData(payload).Data, &validGrant); err != nil {
		t.Fatalf("decode valid post grant: %v", err)
	}
	putRequest, _ = http.NewRequest(http.MethodPut, validGrant.UploadURL, bytes.NewReader(validPostData))
	putRequest.Header.Set("Content-Type", "image/png")
	putResponse, err = http.DefaultClient.Do(putRequest)
	if err != nil {
		t.Fatalf("PUT valid post image: %v", err)
	}
	_ = putResponse.Body.Close()
	if putResponse.StatusCode != http.StatusOK {
		t.Fatalf("PUT valid post image status = %d", putResponse.StatusCode)
	}
	response, payload = doJSON(http.MethodPost, "/api/v1/media/uploads/"+validGrant.UploadID+"/complete", accessToken, nil)
	if response.StatusCode != http.StatusAccepted {
		t.Fatalf("complete valid post image status = %d body=%s", response.StatusCode, payload)
	}
	env.drainProcessor(processor)

	// A READY media upload may be used once, and duplicates in one request are rejected.
	response, payload = doJSON(http.MethodPost, "/api/v1/posts", accessToken, map[string]any{
		"content": "duplicate media", "visibility": "PUBLIC",
		"media": []map[string]any{{"mediaId": validGrant.UploadID}, {"mediaId": validGrant.UploadID}},
	})
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("duplicate media status = %d body=%s", response.StatusCode, payload)
	}
	response, payload = doJSON(http.MethodPost, "/api/v1/posts", accessToken, map[string]any{
		"content": "avatar media cannot attach", "visibility": "PUBLIC",
		"media": []map[string]any{{"mediaId": grant.UploadID}},
	})
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("avatar media on post status = %d body=%s", response.StatusCode, payload)
	}
	response, payload = doJSON(http.MethodPost, "/api/v1/posts", accessToken, map[string]any{
		"content": "with uploaded image", "visibility": "PUBLIC",
		"media": []map[string]any{{"mediaId": validGrant.UploadID}},
	})
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("create post with media status = %d body=%s", response.StatusCode, payload)
	}
	var postResponse struct {
		ID    string `json:"id"`
		Media []struct {
			URL     string  `json:"url"`
			Type    string  `json:"type"`
			Width   *int    `json:"width"`
			Height  *int    `json:"height"`
			MediaID *string `json:"mediaId"`
		} `json:"media"`
	}
	if err := json.Unmarshal(decodeData(payload).Data, &postResponse); err != nil {
		t.Fatalf("decode created post: %v", err)
	}
	if len(postResponse.Media) != 1 {
		t.Fatalf("created post media = %+v", postResponse.Media)
	}
	attachment := postResponse.Media[0]
	if attachment.Type != "IMAGE" || attachment.MediaID == nil || *attachment.MediaID != validGrant.UploadID ||
		attachment.Width == nil || *attachment.Width != 72 || attachment.Height == nil || *attachment.Height != 36 ||
		!strings.HasPrefix(attachment.URL, "http://cdn.test/api/v1/media-files/") {
		t.Fatalf("created post attachment = %+v", attachment)
	}
	publicPostURL, err := url.Parse(attachment.URL)
	if err != nil {
		t.Fatalf("parse public post media URL: %v", err)
	}
	publicPostResponse, err := http.Get(httpServer.URL + publicPostURL.Path)
	if err != nil {
		t.Fatalf("GET public post media: %v", err)
	}
	_, _ = io.Copy(io.Discard, publicPostResponse.Body)
	_ = publicPostResponse.Body.Close()
	if publicPostResponse.StatusCode != http.StatusOK ||
		publicPostResponse.Header.Get("Cache-Control") != "public, max-age=60" {
		t.Fatalf("public post media status=%d headers=%v", publicPostResponse.StatusCode, publicPostResponse.Header)
	}
	response, payload = doJSON(http.MethodPatch, "/api/v1/posts/"+postResponse.ID, accessToken, map[string]any{
		"visibility": "FOLLOWERS",
	})
	if response.StatusCode != http.StatusOK {
		t.Fatalf("tighten post visibility status = %d body=%s", response.StatusCode, payload)
	}
	restrictedResponse, err := http.Get(httpServer.URL + publicPostURL.Path)
	if err != nil {
		t.Fatalf("GET formerly public media after visibility change: %v", err)
	}
	_, _ = io.Copy(io.Discard, restrictedResponse.Body)
	_ = restrictedResponse.Body.Close()
	if restrictedResponse.StatusCode != http.StatusNotFound {
		t.Fatalf("formerly public media status = %d, want 404", restrictedResponse.StatusCode)
	}
	response, payload = doJSON(http.MethodPost, "/api/v1/posts", accessToken, map[string]any{
		"content": "reuse media", "visibility": "PUBLIC",
		"media": []map[string]any{{"mediaId": validGrant.UploadID}},
	})
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("reused media status = %d body=%s", response.StatusCode, payload)
	}
	response, payload = doJSON(http.MethodDelete, "/api/v1/posts/"+postResponse.ID, accessToken, nil)
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusNoContent {
		t.Fatalf("delete post status = %d body=%s", response.StatusCode, payload)
	}
	var postMediaStatus string
	if err := env.db.Pool.QueryRow(context.Background(), `SELECT "status" FROM "MediaAsset" WHERE "id"=$1`, validGrant.UploadID).Scan(&postMediaStatus); err != nil {
		t.Fatalf("load post media status: %v", err)
	}
	if postMediaStatus != "DELETED" {
		t.Fatalf("media status after post delete = %q, want DELETED", postMediaStatus)
	}

	privateView := env.readyUpload(userID, "POST_IMAGE", "image/png", imageBytes(t, 40, 24))
	response, payload = doJSON(http.MethodPost, "/api/v1/posts", accessToken, map[string]any{
		"content": "private media", "visibility": "FOLLOWERS",
		"media": []map[string]any{{"mediaId": privateView.ID}},
	})
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("create private-media post status = %d body=%s", response.StatusCode, payload)
	}
	var privatePost struct {
		Media []struct {
			URL string `json:"url"`
		} `json:"media"`
	}
	if err := json.Unmarshal(decodeData(payload).Data, &privatePost); err != nil {
		t.Fatalf("decode private post: %v", err)
	}
	if len(privatePost.Media) != 1 {
		t.Fatalf("private post media = %+v", privatePost.Media)
	}
	signedURL, err := url.Parse(privatePost.Media[0].URL)
	if err != nil {
		t.Fatalf("parse private media URL: %v", err)
	}
	if signedURL.Query().Get("expires") == "" || signedURL.Query().Get("signature") == "" {
		t.Fatalf("private media URL is not signed: %q", privatePost.Media[0].URL)
	}
	localURL := httpServer.URL + signedURL.Path + "?" + signedURL.RawQuery
	signedResponse, err := http.Get(localURL)
	if err != nil {
		t.Fatalf("GET signed private media: %v", err)
	}
	_, _ = io.Copy(io.Discard, signedResponse.Body)
	_ = signedResponse.Body.Close()
	if signedResponse.StatusCode != http.StatusOK ||
		signedResponse.Header.Get("Cache-Control") != "private, no-store" {
		t.Fatalf("signed private media status=%d headers=%v", signedResponse.StatusCode, signedResponse.Header)
	}

	unsignedResponse, err := http.Get(httpServer.URL + signedURL.Path)
	if err != nil {
		t.Fatalf("GET unsigned private media: %v", err)
	}
	_, _ = io.Copy(io.Discard, unsignedResponse.Body)
	_ = unsignedResponse.Body.Close()
	if unsignedResponse.StatusCode != http.StatusNotFound {
		t.Fatalf("unsigned private media status = %d, want 404", unsignedResponse.StatusCode)
	}

	tamperedQuery := signedURL.Query()
	tamperedQuery.Set("signature", "invalid")
	tamperedResponse, err := http.Get(httpServer.URL + signedURL.Path + "?" + tamperedQuery.Encode())
	if err != nil {
		t.Fatalf("GET tampered private media: %v", err)
	}
	_, _ = io.Copy(io.Discard, tamperedResponse.Body)
	_ = tamperedResponse.Body.Close()
	if tamperedResponse.StatusCode != http.StatusNotFound {
		t.Fatalf("tampered private media status = %d, want 404", tamperedResponse.StatusCode)
	}

	expiredQuery := signedURL.Query()
	expiredQuery.Set("expires", "1")
	expiredResponse, err := http.Get(httpServer.URL + signedURL.Path + "?" + expiredQuery.Encode())
	if err != nil {
		t.Fatalf("GET expired private media: %v", err)
	}
	_, _ = io.Copy(io.Discard, expiredResponse.Body)
	_ = expiredResponse.Body.Close()
	if expiredResponse.StatusCode != http.StatusNotFound {
		t.Fatalf("expired private media status = %d, want 404", expiredResponse.StatusCode)
	}
}
