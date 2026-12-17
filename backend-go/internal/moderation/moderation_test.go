package moderation

import (
	"context"
	"testing"
	"time"

	"campus-hive/backend-go/internal/database"
	"campus-hive/backend-go/internal/testutil"

	"github.com/google/uuid"
)

func seedUser(t *testing.T, db *database.DB, role string) string {
	t.Helper()
	id := uuid.NewString()
	now := time.Now().UTC()
	if _, err := db.Pool.Exec(context.Background(), `
		INSERT INTO "User" ("id","email","passwordHash","role","verificationStatus","createdAt","updatedAt")
		VALUES ($1,$2,'hash',$3,'UNVERIFIED',$4,$4)`,
		id, id+"@test.local", role, now); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	return id
}

func TestCreateReportAndSuspendUser(t *testing.T) {
	testutil.SkipIfNoDatabase(t)
	testutil.ResetDatabase(t)
	db := testutil.OpenDB(t)
	defer db.Close()

	reporterID := seedUser(t, db, "STUDENT")
	targetID := seedUser(t, db, "STUDENT")
	moderatorID := seedUser(t, db, "MODERATOR")
	service := NewService(db)

	details := "Repeated harassment"
	report, err := service.CreateReport(context.Background(), reporterID, "USER", targetID, "Harassment", &details)
	if err != nil {
		t.Fatalf("CreateReport: %v", err)
	}
	if report.Status != "OPEN" || report.TargetType != "USER" || report.TargetID != targetID {
		t.Fatalf("unexpected report: %+v", report)
	}
	if _, err := service.CreateReport(context.Background(), reporterID, "USER", targetID, "Harassment", nil); err == nil {
		t.Fatal("duplicate open report should be rejected")
	}

	var reportCount, auditCount int
	if err := db.Pool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM "Report" WHERE "reporterId" = $1 AND "targetId" = $2`,
		reporterID, targetID).Scan(&reportCount); err != nil {
		t.Fatalf("query reports: %v", err)
	}
	if err := db.Pool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM "AuditLog" WHERE "actorId" = $1 AND "action" = 'REPORT_CREATED'`,
		reporterID).Scan(&auditCount); err != nil {
		t.Fatalf("query report audit: %v", err)
	}
	if reportCount != 1 || auditCount != 1 {
		t.Fatalf("reportCount=%d auditCount=%d, want 1/1", reportCount, auditCount)
	}

	if err := service.SuspendUser(context.Background(), moderatorID, targetID, "Confirmed harassment"); err != nil {
		t.Fatalf("SuspendUser: %v", err)
	}
	var isActive bool
	if err := db.Pool.QueryRow(context.Background(), `SELECT "isActive" FROM "User" WHERE "id" = $1`, targetID).Scan(&isActive); err != nil {
		t.Fatalf("query suspended user: %v", err)
	}
	if isActive {
		t.Fatal("suspended user should be inactive")
	}

	resolved, err := service.ResolveReport(context.Background(), moderatorID, report.ID, "ACTIONED", "User suspended")
	if err != nil {
		t.Fatalf("ResolveReport: %v", err)
	}
	if resolved.Status != "ACTIONED" {
		t.Fatalf("resolved status = %q, want ACTIONED", resolved.Status)
	}
	var actionAuditCount, resolveAuditCount int
	if err := db.Pool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM "AuditLog" WHERE "actorId" = $1 AND "action" = 'USER_SUSPENDED'`,
		moderatorID).Scan(&actionAuditCount); err != nil {
		t.Fatalf("query suspension audit: %v", err)
	}
	if err := db.Pool.QueryRow(context.Background(),
		`SELECT COUNT(*) FROM "AuditLog" WHERE "actorId" = $1 AND "action" = 'REPORT_RESOLVED'`,
		moderatorID).Scan(&resolveAuditCount); err != nil {
		t.Fatalf("query resolution audit: %v", err)
	}
	if actionAuditCount != 1 || resolveAuditCount != 1 {
		t.Fatalf("actionAuditCount=%d resolveAuditCount=%d, want 1/1", actionAuditCount, resolveAuditCount)
	}
}
