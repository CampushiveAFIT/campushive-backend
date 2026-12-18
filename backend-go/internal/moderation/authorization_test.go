package moderation

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"campus-hive/backend-go/internal/database"
	"campus-hive/backend-go/internal/httpx"
	"campus-hive/backend-go/internal/identity"
	"campus-hive/backend-go/internal/testutil"

	"github.com/google/uuid"
)

func seedModerationUniversity(t *testing.T, db *database.DB) string {
	t.Helper()
	universityID := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool.Exec(context.Background(), `
		INSERT INTO "University" ("id","name","slug","createdAt","updatedAt")
		VALUES ($1,'Test University',$2,$3,$3)`,
		universityID, universityID, now); err != nil {
		t.Fatalf("seed university: %v", err)
	}
	return universityID
}

func seedMembership(t *testing.T, db *database.DB, userID, universityID, role, status string) {
	t.Helper()
	now := time.Now().UTC()
	if _, err := db.Pool.Exec(context.Background(), `
		INSERT INTO "UniversityMembership" ("id","userId","universityId","role","status","verificationStatus","createdAt","updatedAt")
		VALUES ($1,$2,$3,$4,$5,'UNVERIFIED',$6,$6)`,
		uuid.NewString(), userID, universityID, role, status, now); err != nil {
		t.Fatalf("seed university membership: %v", err)
	}
}

func TestRequireCurrentModeratorRejectsDemotedModeratorWithOldToken(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	userID := seedUser(t, db, "MODERATOR")
	handler := RequireCurrentModerator(db)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	request := httptest.NewRequest(http.MethodGet, "/moderation/reports", nil)
	request = request.WithContext(identity.WithPrincipal(request.Context(), identity.Principal{
		Subject: userID,
		Role:    "MODERATOR",
	}))

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("active moderator status = %d, want %d", recorder.Code, http.StatusNoContent)
	}

	if _, err := db.Pool.Exec(context.Background(),
		`UPDATE "User" SET "role" = 'STUDENT' WHERE "id" = $1`, userID); err != nil {
		t.Fatalf("demote moderator: %v", err)
	}

	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("demoted moderator with stale role claim status = %d, want %d: %s",
			recorder.Code, http.StatusForbidden, recorder.Body.String())
	}
}

func TestRequireCurrentModeratorUsesActiveUniversityMembership(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	universityID := seedModerationUniversity(t, db)
	userID := seedUser(t, db, "STUDENT")
	seedMembership(t, db, userID, universityID, "STAFF", "ACTIVE")

	handler := RequireCurrentModerator(db)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	request := httptest.NewRequest(http.MethodGet, "/moderation/reports", nil)
	request = request.WithContext(identity.WithPrincipal(request.Context(), identity.Principal{
		Subject: userID,
		Role:    "STUDENT",
	}))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("active university STAFF membership status = %d, want %d", recorder.Code, http.StatusNoContent)
	}

	if _, err := db.Pool.Exec(context.Background(),
		`UPDATE "UniversityMembership" SET "status"='REVOKED' WHERE "userId"=$1 AND "universityId"=$2`,
		userID, universityID); err != nil {
		t.Fatalf("revoke membership: %v", err)
	}
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("revoked membership status = %d, want %d", recorder.Code, http.StatusForbidden)
	}
}

func TestRequireCurrentModeratorDoesNotTrustStaffUserRoleOrStaleMembershipClaim(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	userID := seedUser(t, db, "STAFF")
	handler := RequireCurrentModerator(db)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Fatal("unauthorized principal reached moderator endpoint")
	}))
	request := httptest.NewRequest(http.MethodGet, "/moderation/reports", nil)
	request = request.WithContext(identity.WithPrincipal(request.Context(), identity.Principal{
		Subject: userID,
		Role:    "MODERATOR",
	}))
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("STAFF user role without membership status = %d, want %d", recorder.Code, http.StatusForbidden)
	}
}

func TestRequireCurrentModeratorRejectsChangedMembershipRoleAndMissingActor(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	universityID := seedModerationUniversity(t, db)
	userID := seedUser(t, db, "STUDENT")
	seedMembership(t, db, userID, universityID, "STAFF", "ACTIVE")
	handler := RequireCurrentModerator(db)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	request := httptest.NewRequest(http.MethodGet, "/moderation/reports", nil)
	request = request.WithContext(identity.WithPrincipal(request.Context(), identity.Principal{
		Subject: userID,
		Role:    "MODERATOR",
	}))

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("active staff membership status = %d, want %d", recorder.Code, http.StatusNoContent)
	}

	if _, err := db.Pool.Exec(context.Background(),
		`UPDATE "UniversityMembership" SET "role"='STUDENT' WHERE "userId"=$1 AND "universityId"=$2`,
		userID, universityID); err != nil {
		t.Fatalf("change membership role: %v", err)
	}
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("changed membership role status = %d, want %d", recorder.Code, http.StatusForbidden)
	}

	if _, err := db.Pool.Exec(context.Background(), `DELETE FROM "User" WHERE "id"=$1`, userID); err != nil {
		t.Fatalf("delete moderator: %v", err)
	}
	recorder = httptest.NewRecorder()
	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusForbidden {
		t.Fatalf("missing moderator status = %d, want %d", recorder.Code, http.StatusForbidden)
	}
}

func TestRequireCurrentModeratorFailsClosedWithoutDatabase(t *testing.T) {
	handler := RequireCurrentModerator(nil)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("handler ran without current-role verification")
	}))
	request := httptest.NewRequest(http.MethodGet, "/moderation/reports", nil)
	request = request.WithContext(identity.WithPrincipal(request.Context(), identity.Principal{
		Subject: "user-id",
		Role:    "MODERATOR",
	}))
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status without role database = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
}

func TestRequireCurrentModeratorFailsClosedOnDatabaseError(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	db := testutil.OpenDB(t)
	db.Close()
	handler := RequireCurrentModerator(db)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		t.Fatal("handler ran when moderator role lookup failed")
	}))
	request := httptest.NewRequest(http.MethodGet, "/moderation/reports", nil)
	request = request.WithContext(identity.WithPrincipal(request.Context(), identity.Principal{
		Subject: uuid.NewString(),
		Role:    "MODERATOR",
	}))
	recorder := httptest.NewRecorder()

	handler.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status on role database error = %d, want %d", recorder.Code, http.StatusInternalServerError)
	}
}

func TestUniversityModeratorCanOnlyListAndResolveReportsInTheirUniversity(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	universityA := seedModerationUniversity(t, db)
	universityB := seedModerationUniversity(t, db)
	moderatorID := seedUser(t, db, "STAFF")
	reporterID := seedUser(t, db, "STUDENT")
	targetA := seedUser(t, db, "STUDENT")
	targetB := seedUser(t, db, "STUDENT")
	seedMembership(t, db, moderatorID, universityA, "ADMIN", "ACTIVE")
	seedMembership(t, db, targetA, universityA, "STUDENT", "ACTIVE")
	seedMembership(t, db, targetB, universityB, "STUDENT", "ACTIVE")
	service := NewService(db)
	reportA, err := service.CreateReport(context.Background(), reporterID, "USER", targetA, "Reason A", nil)
	if err != nil {
		t.Fatalf("create in-scope report: %v", err)
	}
	reportB, err := service.CreateReport(context.Background(), reporterID, "USER", targetB, "Reason B", nil)
	if err != nil {
		t.Fatalf("create out-of-scope report: %v", err)
	}

	reports, err := service.ListReports(context.Background(), moderatorID, "", 100)
	if err != nil {
		t.Fatalf("list scoped reports: %v", err)
	}
	if len(reports) != 1 || reports[0].ID != reportA.ID {
		t.Fatalf("scoped reports = %#v, want only %s", reports, reportA.ID)
	}
	globalModeratorID := seedUser(t, db, "MODERATOR")
	globalReports, err := service.ListReports(context.Background(), globalModeratorID, "", 100)
	if err != nil {
		t.Fatalf("list global reports: %v", err)
	}
	if len(globalReports) != 2 {
		t.Fatalf("global report count = %d, want 2", len(globalReports))
	}

	if _, err := service.ResolveReport(context.Background(), moderatorID, reportB.ID, "ACTIONED", "Outside scope"); err == nil {
		t.Fatal("university moderator resolved an out-of-scope report")
	} else if apiErr, ok := err.(*httpx.APIError); !ok || apiErr.Status != http.StatusForbidden {
		t.Fatalf("out-of-scope resolution error = %v, want 403", err)
	}
	resolved, err := service.ResolveReport(context.Background(), moderatorID, reportA.ID, "ACTIONED", "In scope")
	if err != nil || resolved.Status != "ACTIONED" {
		t.Fatalf("in-scope resolution = %+v, %v", resolved, err)
	}
}

func TestScopedSuspensionRequiresMatchingActiveMembershipAndActiveTarget(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	universityA := seedModerationUniversity(t, db)
	universityB := seedModerationUniversity(t, db)
	moderatorID := seedUser(t, db, "STUDENT")
	targetA := seedUser(t, db, "STUDENT")
	targetB := seedUser(t, db, "STUDENT")
	inactiveTarget := seedUser(t, db, "STUDENT")
	seedMembership(t, db, moderatorID, universityA, "MODERATOR", "ACTIVE")
	seedMembership(t, db, targetA, universityA, "STUDENT", "ACTIVE")
	seedMembership(t, db, targetB, universityB, "STUDENT", "ACTIVE")
	seedMembership(t, db, inactiveTarget, universityA, "STUDENT", "ACTIVE")
	if _, err := db.Pool.Exec(context.Background(),
		`UPDATE "User" SET "isActive"=false WHERE "id"=$1`, inactiveTarget); err != nil {
		t.Fatalf("deactivate target: %v", err)
	}
	service := NewService(db)

	if err := service.SuspendUser(context.Background(), moderatorID, targetB, "Outside scope"); err == nil {
		t.Fatal("university moderator suspended an out-of-scope user")
	} else if apiErr, ok := err.(*httpx.APIError); !ok || apiErr.Status != http.StatusForbidden {
		t.Fatalf("out-of-scope suspension error = %v, want 403", err)
	}
	if err := service.SuspendUser(context.Background(), moderatorID, inactiveTarget, "Inactive target"); err == nil {
		t.Fatal("inactive target was suspended")
	} else if apiErr, ok := err.(*httpx.APIError); !ok || apiErr.Status != http.StatusNotFound {
		t.Fatalf("inactive target error = %v, want 404", err)
	}
	var inactiveAuditCount int
	if err := db.Pool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM "AuditLog" WHERE "targetId"=$1 AND "action"='USER_SUSPENDED'`, inactiveTarget,
	).Scan(&inactiveAuditCount); err != nil {
		t.Fatalf("count inactive target audit records: %v", err)
	}
	if inactiveAuditCount != 0 {
		t.Fatalf("inactive target has %d suspension audit records, want 0", inactiveAuditCount)
	}
	if err := service.SuspendUser(context.Background(), moderatorID, targetA, "In scope"); err != nil {
		t.Fatalf("in-scope suspension: %v", err)
	}

	var active bool
	if err := db.Pool.QueryRow(context.Background(),
		`SELECT "isActive" FROM "User" WHERE "id"=$1`, targetB).Scan(&active); err != nil {
		t.Fatalf("read out-of-scope target status: %v", err)
	}
	if !active {
		t.Fatal("out-of-scope target was modified")
	}
}

func TestGlobalModeratorCanSuspendOutsideTheirMemberships(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	moderatorID := seedUser(t, db, "MODERATOR")
	targetID := seedUser(t, db, "STUDENT")
	if err := NewService(db).SuspendUser(context.Background(), moderatorID, targetID, "Global action"); err != nil {
		t.Fatalf("global moderator suspension: %v", err)
	}
}

func TestTargetUniversityScopeDerivation(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	universityID := seedModerationUniversity(t, db)
	authorID := seedUser(t, db, "STUDENT")
	userTargetID := seedUser(t, db, "STUDENT")
	seedMembership(t, db, userTargetID, universityID, "STUDENT", "ACTIVE")
	now := time.Now().UTC()

	postID := uuid.NewString()
	if _, err := db.Pool.Exec(context.Background(), `
		INSERT INTO "Post" ("id","authorId","universityId","content","createdAt","updatedAt")
		VALUES ($1,$2,$3,'post',$4,$4)`, postID, authorID, universityID, now); err != nil {
		t.Fatalf("seed post: %v", err)
	}
	commentID := uuid.NewString()
	if _, err := db.Pool.Exec(context.Background(), `
		INSERT INTO "Comment" ("id","postId","authorId","content","createdAt","updatedAt")
		VALUES ($1,$2,$3,'comment',$4,$4)`, commentID, postID, authorID, now); err != nil {
		t.Fatalf("seed comment: %v", err)
	}
	communityID := uuid.NewString()
	if _, err := db.Pool.Exec(context.Background(), `
		INSERT INTO "Community" ("id","universityId","name","slug","createdAt","updatedAt")
		VALUES ($1,$2,'Test community',$3,$4,$4)`, communityID, universityID, communityID, now); err != nil {
		t.Fatalf("seed community: %v", err)
	}
	eventID := uuid.NewString()
	if _, err := db.Pool.Exec(context.Background(), `
		INSERT INTO "Event" ("id","organizerId","universityId","title","startsAt","capacity","createdAt","updatedAt")
		VALUES ($1,$2,$3,'Test event',$4,10,$4,$4)`, eventID, authorID, universityID, now); err != nil {
		t.Fatalf("seed event: %v", err)
	}

	for _, target := range []struct {
		targetType string
		targetID   string
	}{
		{"USER", userTargetID},
		{"POST", postID},
		{"COMMENT", commentID},
		{"COMMUNITY", communityID},
		{"EVENT", eventID},
	} {
		t.Run(target.targetType, func(t *testing.T) {
			ids, err := targetUniversityIDs(context.Background(), db.Pool, target.targetType, target.targetID)
			if err != nil {
				t.Fatalf("targetUniversityIDs: %v", err)
			}
			if len(ids) != 1 || ids[0] != universityID {
				t.Fatalf("university ids = %v, want [%s]", ids, universityID)
			}
		})
	}
}

func TestScopedModeratorCannotModerateMessageWithoutUniversityAssociation(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	universityID := seedModerationUniversity(t, db)
	moderatorID := seedUser(t, db, "STAFF")
	seedMembership(t, db, moderatorID, universityID, "STAFF", "ACTIVE")
	scope, err := loadModeratorScope(context.Background(), db.Pool, moderatorID)
	if err != nil {
		t.Fatalf("load moderator scope: %v", err)
	}
	allowed, err := scopeCanModerateTarget(context.Background(), db.Pool, scope, "MESSAGE", uuid.NewString())
	if err != nil {
		t.Fatalf("check message scope: %v", err)
	}
	if allowed {
		t.Fatal("scoped moderator received authority over a message with no university association")
	}
}

func TestReportViewDoesNotExposeVerificationOrMatricFields(t *testing.T) {
	payload, err := json.Marshal(ReportView{
		ID: "report-id", TargetType: "USER", TargetID: "target-id", Reason: "reported",
	})
	if err != nil {
		t.Fatalf("marshal report response: %v", err)
	}
	for _, privateField := range []string{"matricNumber", "verificationStatus", "verificationHistory"} {
		if strings.Contains(string(payload), privateField) {
			t.Errorf("report response contains private field %q: %s", privateField, payload)
		}
	}
}
