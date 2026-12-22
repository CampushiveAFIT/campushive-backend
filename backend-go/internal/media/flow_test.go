package media_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"campus-hive/backend-go/internal/config"
	"campus-hive/backend-go/internal/database"
	"campus-hive/backend-go/internal/httpx"
	"campus-hive/backend-go/internal/media"
	"campus-hive/backend-go/internal/testutil"
	"campus-hive/backend-go/internal/users"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type mediaEnv struct {
	t      *testing.T
	db     *database.DB
	cfg    config.MediaCfg
	local  *media.Local
	svc    *media.Service
	server *httptest.Server
}

func newMediaEnv(t *testing.T) *mediaEnv {
	t.Helper()
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	dir := t.TempDir()
	cfg := config.MediaCfg{
		Driver:              "local",
		LocalDir:            dir,
		SigningSecret:       "integration-test-signing-secret",
		PublicBaseURL:       "http://cdn.test/api/v1/media-files",
		UploadTTLSec:        60,
		MaxAvatarBytes:      1 << 20,
		MaxImageBytes:       1 << 20,
		MaxVideoBytes:       1 << 20,
		MaxPixels:           2_000_000,
		MaxDimension:        4096,
		CleanupRetentionSec: 0,
		SweepIntervalSec:    60,
	}
	local := media.NewLocal(dir, cfg.SigningSecret)
	svc := media.NewService(db, local, cfg, testutil.TestLogger(t))
	router := chi.NewRouter()
	router.Put("/api/v1/media-storage/{key}", local.HandleUpload)
	server := httptest.NewServer(router)
	t.Cleanup(server.Close)
	return &mediaEnv{t: t, db: db, cfg: cfg, local: local, svc: svc, server: server}
}

func createUser(t *testing.T, db *database.DB) string {
	t.Helper()
	id := uuid.NewString()
	if _, err := db.Pool.Exec(context.Background(), `INSERT INTO "User" ("id","email","passwordHash","updatedAt") VALUES ($1,$2,'test-hash',now())`, id, id+"@example.test"); err != nil {
		t.Fatalf("insert user: %v", err)
	}
	return id
}

func imageBytes(t *testing.T, width, height int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 7), G: uint8(y * 11), B: 99, A: 255})
		}
	}
	var out bytes.Buffer
	if err := png.Encode(&out, img); err != nil {
		t.Fatalf("encode PNG: %v", err)
	}
	return out.Bytes()
}

func (e *mediaEnv) grant(owner, purpose, contentType string, size int64) (media.GrantView, error) {
	return e.svc.CreateUpload(context.Background(), owner, purpose, contentType, size, e.server.URL+"/api/v1")
}

func (e *mediaEnv) upload(owner, purpose, contentType string, data []byte) (string, error) {
	grant, err := e.grant(owner, purpose, contentType, int64(len(data)))
	if err != nil {
		return "", err
	}
	request, err := http.NewRequest(http.MethodPut, grant.UploadURL, bytes.NewReader(data))
	if err != nil {
		return "", err
	}
	for name, value := range grant.Headers {
		request.Header.Set(name, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return "", err
	}
	body, _ := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return "", fmt.Errorf("upload status %d: %s", response.StatusCode, strings.TrimSpace(string(body)))
	}
	return grant.UploadID, nil
}

func (e *mediaEnv) drainProcessor(processor *media.Processor) {
	e.t.Helper()
	for i := 0; i < 10; i++ {
		worked, err := processor.ProcessNext(context.Background())
		if err != nil {
			e.t.Fatalf("ProcessNext: %v", err)
		}
		if !worked {
			return
		}
	}
	e.t.Fatal("processor did not drain")
}

func (e *mediaEnv) readyUpload(owner, purpose, contentType string, data []byte) media.UploadView {
	e.t.Helper()
	id, err := e.upload(owner, purpose, contentType, data)
	if err != nil {
		e.t.Fatalf("upload: %v", err)
	}
	completed, err := e.svc.CompleteUpload(context.Background(), owner, id)
	if err != nil {
		e.t.Fatalf("CompleteUpload: %v", err)
	}
	if completed.Status != "PROCESSING" {
		e.t.Fatalf("status after complete = %q, want PROCESSING", completed.Status)
	}
	processor := media.NewProcessor(e.db, e.local, e.cfg, testutil.TestLogger(e.t))
	e.drainProcessor(processor)
	view, err := e.svc.GetUpload(context.Background(), owner, id)
	if err != nil {
		e.t.Fatalf("GetUpload: %v", err)
	}
	if view.Status != "READY" {
		e.t.Fatalf("status = %q errorCode=%v, want READY", view.Status, view.ErrorCode)
	}
	return view
}

func keyFromURL(t *testing.T, raw string) string {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse public URL: %v", err)
	}
	parts := strings.Split(strings.Trim(parsed.Path, "/"), "/")
	if len(parts) == 0 {
		t.Fatalf("no key in URL %q", raw)
	}
	return parts[len(parts)-1]
}

func auditActions(t *testing.T, db *database.DB, mediaID string) map[string]int {
	t.Helper()
	rows, err := db.Pool.Query(context.Background(), `SELECT "action" FROM "AuditLog" WHERE "targetId" = $1 AND "targetType" = 'MEDIA'`, mediaID)
	if err != nil {
		t.Fatalf("query audit logs: %v", err)
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var action string
		if err := rows.Scan(&action); err != nil {
			t.Fatalf("scan audit: %v", err)
		}
		counts[action]++
	}
	return counts
}

func TestLocalMediaLifecycleOwnershipAndCleanup(t *testing.T) {
	env := newMediaEnv(t)
	ctx := context.Background()
	alice := createUser(t, env.db)
	bob := createUser(t, env.db)

	view := env.readyUpload(alice, "AVATAR", "image/png", imageBytes(t, 80, 40))
	if view.Width == nil || *view.Width != 80 || view.Height == nil || *view.Height != 40 {
		t.Fatalf("dimensions = %v x %v, want 80x40", view.Width, view.Height)
	}
	if !strings.HasPrefix(view.URL, "http://cdn.test/api/v1/media-files/") || view.ThumbnailURL == "" {
		t.Fatalf("ready URLs = %q thumbnail %q", view.URL, view.ThumbnailURL)
	}
	outputKey := keyFromURL(t, view.URL)
	thumbKey := keyFromURL(t, view.ThumbnailURL)
	if outputKey == thumbKey {
		t.Fatal("output and thumbnail keys should differ")
	}
	publicFile, err := env.svc.PublicFile(ctx, outputKey)
	if err != nil || publicFile.ContentType != "image/jpeg" {
		t.Fatalf("output PublicFile = %+v err=%v, want image/jpeg", publicFile, err)
	}
	thumbFile, err := env.svc.PublicFile(ctx, thumbKey)
	if err != nil || thumbFile.ContentType != "image/jpeg" {
		t.Fatalf("thumb PublicFile = %+v err=%v, want image/jpeg", thumbFile, err)
	}
	var originalKey string
	if err := env.db.Pool.QueryRow(ctx, `SELECT "storageKey" FROM "MediaAsset" WHERE "id"=$1`, view.ID).Scan(&originalKey); err != nil {
		t.Fatalf("load original key: %v", err)
	}
	if _, err := env.local.Stat(ctx, originalKey); err != nil {
		t.Fatalf("original object should be retained until upload grant expiry, err=%v", err)
	}
	var uploadExpiresAt time.Time
	if err := env.db.Pool.QueryRow(ctx, `SELECT "uploadExpiresAt" FROM "MediaAsset" WHERE "id"=$1`, view.ID).Scan(&uploadExpiresAt); err != nil {
		t.Fatalf("load upload grant expiry: %v", err)
	}
	replayGrant, err := env.local.PresignPut(ctx, media.PresignPutRequest{
		Key: originalKey, ContentType: "image/png", MaxBytes: view.SizeBytes, ExpiresAt: uploadExpiresAt,
		BaseURL: env.server.URL + "/api/v1",
	})
	if err != nil {
		t.Fatalf("create replay test grant: %v", err)
	}
	replayRequest, err := http.NewRequest(http.MethodPut, replayGrant.URL, bytes.NewReader(imageBytes(t, 80, 40)))
	if err != nil {
		t.Fatalf("create replay request: %v", err)
	}
	replayRequest.Header.Set("Content-Type", "image/png")
	replayResponse, err := http.DefaultClient.Do(replayRequest)
	if err != nil {
		t.Fatalf("replay completed upload grant: %v", err)
	}
	_ = replayResponse.Body.Close()
	if replayResponse.StatusCode != http.StatusConflict {
		t.Fatalf("replay completed upload grant status = %d, want 409", replayResponse.StatusCode)
	}

	if _, err := env.db.Pool.Exec(ctx, `
		UPDATE "MediaAsset" SET "uploadExpiresAt"=now() - interval '1 second' WHERE "id"=$1`, view.ID); err != nil {
		t.Fatalf("expire upload grant for cleanup test: %v", err)
	}
	processor := media.NewProcessor(env.db, env.local, env.cfg, testutil.TestLogger(t))
	if err := processor.Sweep(ctx); err != nil {
		t.Fatalf("sweep expired source object: %v", err)
	}
	if _, err := env.local.Stat(ctx, originalKey); !errors.Is(err, media.ErrObjectNotFound) {
		t.Fatalf("original object should be removed after grant expiry, err=%v", err)
	}
	actions := auditActions(t, env.db, view.ID)
	for _, action := range []string{"MEDIA_UPLOAD_GRANTED", "MEDIA_UPLOAD_COMPLETED", "MEDIA_PROCESSED"} {
		if actions[action] == 0 {
			t.Fatalf("missing audit action %s in %v", action, actions)
		}
	}

	// Cross-user access must look like a missing upload and leaks nothing.
	if _, err := env.svc.GetUpload(ctx, bob, view.ID); err == nil {
		t.Fatal("another user could read the upload")
	}
	if _, err := env.svc.CompleteUpload(ctx, bob, view.ID); err == nil {
		t.Fatal("another user could complete the upload")
	}
	if _, err := env.svc.DeleteUpload(ctx, bob, view.ID); err == nil {
		t.Fatal("another user could delete the upload")
	}

	usersSvc := users.NewService(env.db,
		users.WithMediaPublicBase("http://cdn.test/api/v1/media-files"),
		users.WithMediaCleanupRetention(0),
	)
	updated, err := usersSvc.UpdateProfile(ctx, alice, users.ProfileUpdate{
		AvatarMediaID: users.UpdateValue{Present: true, Text: view.ID},
	})
	if err != nil {
		t.Fatalf("attach avatar: %v", err)
	}
	if updated.AvatarURL == nil || *updated.AvatarURL != view.URL || updated.AvatarMediaID == nil || *updated.AvatarMediaID != view.ID {
		t.Fatalf("updated avatar fields url=%v media=%v, want %q %q", updated.AvatarURL, updated.AvatarMediaID, view.URL, view.ID)
	}

	// A READY avatar in use cannot be deleted until it is detached.
	if _, err := env.svc.DeleteUpload(ctx, alice, view.ID); err == nil {
		t.Fatal("in-use avatar upload deletion should conflict")
	}

	second := env.readyUpload(alice, "AVATAR", "image/png", imageBytes(t, 64, 64))
	updated, err = usersSvc.UpdateProfile(ctx, alice, users.ProfileUpdate{
		AvatarMediaID: users.UpdateValue{Present: true, Text: second.ID},
	})
	if err != nil {
		t.Fatalf("replace avatar: %v", err)
	}
	if updated.AvatarURL == nil || *updated.AvatarURL != second.URL {
		t.Fatalf("replacement avatar URL = %v, want %q", updated.AvatarURL, second.URL)
	}
	var oldStatus string
	var oldPurgeAfter *time.Time
	if err := env.db.Pool.QueryRow(ctx, `SELECT "status", "purgeAfter" FROM "MediaAsset" WHERE "id"=$1`, view.ID).Scan(&oldStatus, &oldPurgeAfter); err != nil {
		t.Fatalf("load old media: %v", err)
	}
	if oldStatus != "DELETED" || oldPurgeAfter == nil {
		t.Fatalf("old avatar status=%q purgeAfter=%v, want DELETED scheduled", oldStatus, oldPurgeAfter)
	}
	if _, err := env.local.Stat(ctx, outputKey); err != nil {
		t.Fatalf("old output should remain until purge sweep: %v", err)
	}
	processor = media.NewProcessor(env.db, env.local, env.cfg, testutil.TestLogger(t))
	if err := processor.Sweep(ctx); err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	var oldPurgedAt *time.Time
	if err := env.db.Pool.QueryRow(ctx, `SELECT "purgedAt" FROM "MediaAsset" WHERE "id"=$1`, view.ID).Scan(&oldPurgedAt); err != nil {
		t.Fatalf("load purge state: %v", err)
	}
	if oldPurgedAt == nil {
		t.Fatal("old avatar was not marked purged")
	}
	for _, key := range []string{outputKey, thumbKey} {
		if _, err := env.local.Stat(ctx, key); !errors.Is(err, media.ErrObjectNotFound) {
			t.Fatalf("old avatar object %s still exists, err=%v", key, err)
		}
	}
	if _, err := env.svc.PublicFile(ctx, outputKey); err == nil {
		t.Fatal("purged object should no longer be public")
	}

	// Clearing the avatar must not allow non-READY uploads to be attached.
	if _, err := usersSvc.UpdateProfile(ctx, alice, users.ProfileUpdate{
		AvatarMediaID: users.UpdateValue{Present: true, Null: true},
	}); err != nil {
		t.Fatalf("clear avatar: %v", err)
	}
	cleared, err := usersSvc.Me(ctx, alice)
	if err != nil {
		t.Fatalf("Me: %v", err)
	}
	if cleared.AvatarURL != nil || cleared.AvatarMediaID != nil {
		t.Fatalf("cleared avatar url=%v media=%v", cleared.AvatarURL, cleared.AvatarMediaID)
	}
	notReady, err := env.upload(alice, "AVATAR", "image/png", imageBytes(t, 8, 8))
	if err != nil {
		t.Fatalf("upload pending avatar: %v", err)
	}
	if _, err := usersSvc.UpdateProfile(ctx, alice, users.ProfileUpdate{
		AvatarMediaID: users.UpdateValue{Present: true, Text: notReady},
	}); err == nil {
		t.Fatal("pending upload should not be attachable as avatar")
	}
}

func TestMediaUploadValidationExpiryAndFailures(t *testing.T) {
	env := newMediaEnv(t)
	ctx := context.Background()
	alice := createUser(t, env.db)

	// Magic bytes must match the declared image type.
	wrongMagicID, err := env.upload(alice, "POST_IMAGE", "image/png", []byte("plain text pretending to be png"))
	if err != nil {
		t.Fatalf("upload wrong magic: %v", err)
	}
	if _, err := env.svc.CompleteUpload(ctx, alice, wrongMagicID); err == nil {
		t.Fatal("wrong magic bytes were accepted")
	}
	wrongMagic, err := env.svc.GetUpload(ctx, alice, wrongMagicID)
	if err != nil || wrongMagic.Status != "FAILED" {
		t.Fatalf("wrong magic upload = %+v err=%v", wrongMagic, err)
	}
	if auditActions(t, env.db, wrongMagicID)["MEDIA_UPLOAD_REJECTED"] == 0 {
		t.Fatal("rejected upload was not audited")
	}

	typeMismatchID, err := env.upload(alice, "POST_IMAGE", "image/jpeg", imageBytes(t, 12, 12))
	if err != nil {
		t.Fatalf("upload type mismatch: %v", err)
	}
	if _, err := env.svc.CompleteUpload(ctx, alice, typeMismatchID); err == nil {
		t.Fatal("content type mismatch was accepted")
	}

	// Declared size gates the local signed PUT before processing.
	tiny, err := env.grant(alice, "AVATAR", "image/png", 4)
	if err != nil {
		t.Fatalf("tiny grant: %v", err)
	}
	request, _ := http.NewRequest(http.MethodPut, tiny.UploadURL, bytes.NewReader([]byte("12345")))
	request.Header.Set("Content-Type", "image/png")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("oversize PUT: %v", err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize PUT status = %d, want 413", response.StatusCode)
	}
	if _, err := env.svc.CompleteUpload(ctx, alice, tiny.UploadID); err == nil {
		t.Fatal("missing upload should not complete")
	}

	// Expired grants are rejected and their objects removed.
	expiredID, err := env.upload(alice, "POST_IMAGE", "image/png", imageBytes(t, 16, 16))
	if err != nil {
		t.Fatalf("upload expiring asset: %v", err)
	}
	var expiredKey string
	if err := env.db.Pool.QueryRow(ctx, `SELECT "storageKey" FROM "MediaAsset" WHERE "id"=$1`, expiredID).Scan(&expiredKey); err != nil {
		t.Fatalf("load expiring key: %v", err)
	}
	if _, err := env.db.Pool.Exec(ctx, `UPDATE "MediaAsset" SET "uploadExpiresAt"=now() - interval '1 minute' WHERE "id"=$1`, expiredID); err != nil {
		t.Fatalf("expire upload: %v", err)
	}
	if _, err := env.svc.CompleteUpload(ctx, alice, expiredID); err == nil {
		t.Fatal("expired upload was accepted")
	}
	if _, err := env.local.Stat(ctx, expiredKey); !errors.Is(err, media.ErrObjectNotFound) {
		t.Fatalf("expired upload object remains, err=%v", err)
	}

	// Inactive users cannot create or complete uploads.
	suspendedID, err := env.upload(alice, "POST_IMAGE", "image/png", imageBytes(t, 16, 16))
	if err != nil {
		t.Fatalf("upload for suspension test: %v", err)
	}
	if _, err := env.db.Pool.Exec(ctx, `UPDATE "User" SET "isActive"=false WHERE "id"=$1`, alice); err != nil {
		t.Fatalf("suspend user: %v", err)
	}
	if _, err := env.svc.CompleteUpload(ctx, alice, suspendedID); err == nil {
		t.Fatal("suspended user completed an upload")
	}
	if _, err := env.grant(alice, "POST_IMAGE", "image/png", 100); err == nil {
		t.Fatal("suspended user created an upload grant")
	}
	if _, err := env.db.Pool.Exec(ctx, `UPDATE "User" SET "isActive"=true WHERE "id"=$1`, alice); err != nil {
		t.Fatalf("reactivate user: %v", err)
	}

	// Failed transformation marks FAILED, removes objects, and leaves prior avatars alone.
	first := env.readyUpload(alice, "AVATAR", "image/png", imageBytes(t, 32, 32))
	usersSvc := users.NewService(env.db, users.WithMediaCleanupRetention(0))
	if _, err := usersSvc.UpdateProfile(ctx, alice, users.ProfileUpdate{
		AvatarMediaID: users.UpdateValue{Present: true, Text: first.ID},
	}); err != nil {
		t.Fatalf("attach first avatar: %v", err)
	}
	failingID, err := env.upload(alice, "AVATAR", "image/png", imageBytes(t, 24, 24))
	if err != nil {
		t.Fatalf("upload failing asset: %v", err)
	}
	if _, err := env.svc.CompleteUpload(ctx, alice, failingID); err != nil {
		t.Fatalf("complete failing asset: %v", err)
	}
	processor := media.NewProcessor(env.db, failingPutStorage{Storage: env.local}, env.cfg, testutil.TestLogger(t))
	env.drainProcessor(processor)
	failed, err := env.svc.GetUpload(ctx, alice, failingID)
	if err != nil || failed.Status != "FAILED" || failed.ErrorCode == nil {
		t.Fatalf("failed upload = %+v err=%v", failed, err)
	}
	me, err := usersSvc.Me(ctx, alice)
	if err != nil || me.AvatarMediaID == nil || *me.AvatarMediaID != first.ID {
		t.Fatalf("existing avatar changed after failed upload: %+v err=%v", me, err)
	}
	if _, err := env.svc.DeleteUpload(ctx, alice, first.ID); err == nil {
		t.Fatal("in-use first avatar should remain protected")
	}
}

type failingPutStorage struct {
	media.Storage
}

func (f failingPutStorage) Put(ctx context.Context, key string, reader io.Reader, size int64, contentType string) error {
	if strings.HasPrefix(key, "o") || strings.HasPrefix(key, "t") {
		return errors.New("simulated processing storage failure")
	}
	return f.Storage.Put(ctx, key, reader, size, contentType)
}

func TestUploadGrantQuotaSerializesConcurrentRequests(t *testing.T) {
	env := newMediaEnv(t)
	ctx := context.Background()
	owner := createUser(t, env.db)

	type result struct {
		err error
	}
	const attempts = 10
	results := make(chan result, attempts)
	var wg sync.WaitGroup
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := env.svc.CreateUpload(ctx, owner, "POST_IMAGE", "image/png", 1, env.server.URL+"/api/v1")
			results <- result{err: err}
		}()
	}
	wg.Wait()
	close(results)

	created, limited := 0, 0
	for result := range results {
		if result.err == nil {
			created++
			continue
		}
		var apiErr *httpx.APIError
		if !errors.As(result.err, &apiErr) || apiErr.Status != http.StatusTooManyRequests {
			t.Fatalf("unexpected grant error: %v", result.err)
		}
		limited++
	}
	if created != 5 || limited != attempts-5 {
		t.Fatalf("created=%d limited=%d; want 5 grants and %d quota responses", created, limited, attempts-5)
	}
	var pending int
	if err := env.db.Pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM "MediaAsset"
		WHERE "ownerId"=$1 AND "status"='PENDING_UPLOAD'`, owner).Scan(&pending); err != nil {
		t.Fatalf("count pending uploads: %v", err)
	}
	if pending != 5 {
		t.Fatalf("pending uploads = %d, want 5", pending)
	}
	if _, err := env.db.Pool.Exec(ctx, `
		UPDATE "MediaAsset" SET "uploadExpiresAt"=now() - interval '1 second'
		WHERE "ownerId"=$1 AND "status"='PENDING_UPLOAD'
		AND "id"=(SELECT "id" FROM "MediaAsset" WHERE "ownerId"=$1 AND "status"='PENDING_UPLOAD' LIMIT 1)`, owner); err != nil {
		t.Fatalf("expire pending grant: %v", err)
	}
	if _, err := env.svc.CreateUpload(ctx, owner, "POST_IMAGE", "image/png", 1, env.server.URL+"/api/v1"); err != nil {
		t.Fatalf("expired grant should not consume active quota: %v", err)
	}

	byteLimitedOwner := createUser(t, env.db)
	videoCfg := env.cfg
	videoCfg.MaxVideoBytes = 100 * 1024 * 1024
	videoService := media.NewService(env.db, env.local, videoCfg, testutil.TestLogger(t))
	for i := 0; i < 2; i++ {
		if _, err := videoService.CreateUpload(ctx, byteLimitedOwner, "POST_VIDEO", "video/mp4",
			100*1024*1024, env.server.URL+"/api/v1"); err != nil {
			t.Fatalf("create byte quota grant %d: %v", i+1, err)
		}
	}
	if _, err := videoService.CreateUpload(ctx, byteLimitedOwner, "POST_VIDEO", "video/mp4",
		1, env.server.URL+"/api/v1"); err == nil {
		t.Fatal("grant exceeded the 200 MiB active reservation quota")
	} else {
		var apiErr *httpx.APIError
		if !errors.As(err, &apiErr) || apiErr.Status != http.StatusTooManyRequests {
			t.Fatalf("byte quota error = %v, want 429", err)
		}
	}
}
