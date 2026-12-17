package moderation

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"campus-hive/backend-go/internal/database"
	"campus-hive/backend-go/internal/httpx"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

type ReportView struct {
	ID         string     `json:"id"`
	ReporterID string     `json:"reporterId"`
	TargetType string     `json:"targetType"`
	TargetID   string     `json:"targetId"`
	Reason     string     `json:"reason"`
	Details    *string    `json:"details"`
	Status     string     `json:"status"`
	ReviewedBy *string    `json:"reviewedById"`
	ReviewedAt *time.Time `json:"reviewedAt"`
	Resolution *string    `json:"resolution"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
}

type Service struct {
	db           *database.DB
	now          func() time.Time
	disconnector UserSocketDisconnector
}

type UserSocketDisconnector interface {
	DisconnectUser(ctx context.Context, userID string) error
}

func NewService(db *database.DB, disconnectors ...UserSocketDisconnector) *Service {
	var disconnector UserSocketDisconnector
	if len(disconnectors) > 0 {
		disconnector = disconnectors[0]
	}
	return &Service{db: db, now: time.Now, disconnector: disconnector}
}

func (s *Service) SetClock(now func() time.Time) {
	s.now = now
}

func (s *Service) CreateReport(ctx context.Context, reporterID, targetType, targetID, reason string, details *string) (ReportView, error) {
	table, ok := reportTargetTable(targetType)
	if !ok {
		return ReportView{}, httpx.ValidationMessage("targetType must be USER, POST, COMMENT, COMMUNITY, EVENT, or MESSAGE.")
	}
	if _, err := uuid.Parse(targetID); err != nil {
		return ReportView{}, httpx.ValidationMessage("targetId must be a valid UUID.")
	}

	var report ReportView
	now := s.now()
	reportID := uuid.NewString()
	err := s.db.InTx(ctx, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM "`+table+`" WHERE "id" = $1)`, targetID,
		).Scan(&exists); err != nil {
			return fmt.Errorf("verify report target: %w", err)
		}
		if !exists {
			return httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "Report target not found.")
		}

		row := tx.QueryRow(ctx, `
			INSERT INTO "Report" ("id","reporterId","targetType","targetId","reason","details","status","createdAt","updatedAt")
			VALUES ($1,$2,$3,$4,$5,$6,'OPEN',$7,$7)
			RETURNING "id","reporterId","targetType","targetId","reason","details","status","reviewedById","reviewedAt","resolution","createdAt","updatedAt"`,
			reportID, reporterID, targetType, targetID, reason, details, now)
		var err error
		report, err = scanReport(row)
		if err != nil {
			if database.IsUniqueViolation(err) {
				return httpx.NewError(http.StatusConflict, "REPORT_ALREADY_OPEN", "An open report for this target already exists.")
			}
			return fmt.Errorf("create report: %w", err)
		}
		if err := insertAuditTx(ctx, tx, reporterID, "REPORT_CREATED", targetType, targetID,
			map[string]any{"reportId": reportID}, now); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return ReportView{}, err
	}
	return report, nil
}

func (s *Service) ListReports(ctx context.Context, status string, limit int) ([]ReportView, error) {
	args := []any{limit}
	query := `
		SELECT "id","reporterId","targetType","targetId","reason","details","status","reviewedById","reviewedAt","resolution","createdAt","updatedAt"
		FROM "Report"`
	if status != "" {
		query += ` WHERE "status" = $2`
		args = append(args, status)
	}
	query += ` ORDER BY "createdAt" DESC LIMIT $1`
	rows, err := s.db.Pool.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list reports: %w", err)
	}
	defer rows.Close()
	reports := make([]ReportView, 0)
	for rows.Next() {
		report, err := scanReportRows(rows)
		if err != nil {
			return nil, err
		}
		reports = append(reports, report)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate reports: %w", err)
	}
	return reports, nil
}

func (s *Service) ResolveReport(ctx context.Context, moderatorID, reportID, status, resolution string) (ReportView, error) {
	var report ReportView
	now := s.now()
	err := s.db.InTx(ctx, func(tx pgx.Tx) error {
		row := tx.QueryRow(ctx, `
			UPDATE "Report"
			SET "status" = $1, "reviewedById" = $2, "reviewedAt" = $3,
			    "resolution" = $4, "updatedAt" = $3
			WHERE "id" = $5
			RETURNING "id","reporterId","targetType","targetId","reason","details","status","reviewedById","reviewedAt","resolution","createdAt","updatedAt"`,
			status, moderatorID, now, resolution, reportID)
		var err error
		report, err = scanReport(row)
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "Report not found.")
			}
			return fmt.Errorf("resolve report: %w", err)
		}
		if err := insertAuditTx(ctx, tx, moderatorID, "REPORT_RESOLVED", "REPORT", report.ID,
			map[string]any{"status": status, "resolution": resolution, "targetType": report.TargetType, "targetId": report.TargetID}, now); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return ReportView{}, err
	}
	return report, nil
}

func (s *Service) SuspendUser(ctx context.Context, moderatorID, targetUserID, reason string) error {
	now := s.now()
	if err := s.db.InTx(ctx, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM "User" WHERE "id" = $1)`, targetUserID).Scan(&exists); err != nil {
			return fmt.Errorf("verify suspension target: %w", err)
		}
		if !exists {
			return httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "User not found.")
		}
		tag, err := tx.Exec(ctx, `UPDATE "User" SET "isActive" = false, "updatedAt" = $1 WHERE "id" = $2`, now, targetUserID)
		if err != nil {
			return fmt.Errorf("suspend user: %w", err)
		}
		if tag.RowsAffected() == 0 {
			return httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "User not found.")
		}
		if _, err := tx.Exec(ctx,
			`UPDATE "RefreshToken" SET "revokedAt" = $1 WHERE "userId" = $2 AND "revokedAt" IS NULL`,
			now, targetUserID); err != nil {
			return fmt.Errorf("revoke suspended user sessions: %w", err)
		}
		return insertAuditTx(ctx, tx, moderatorID, "USER_SUSPENDED", "USER", targetUserID,
			map[string]any{"reason": reason}, now)
	}); err != nil {
		return err
	}
	if s.disconnector != nil {
		if err := s.disconnector.DisconnectUser(ctx, targetUserID); err != nil {
			return fmt.Errorf("user suspended but realtime disconnect failed: %w", err)
		}
	}
	return nil
}

func insertAuditTx(ctx context.Context, tx pgx.Tx, actorID, action, targetType, targetID string, metadata map[string]any, now time.Time) error {
	raw, err := json.Marshal(metadata)
	if err != nil {
		return fmt.Errorf("marshal audit metadata: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO "AuditLog" ("id","actorId","action","targetType","targetId","metadata","createdAt")
		VALUES ($1,$2,$3,$4,$5,$6,$7)`,
		uuid.NewString(), actorID, action, targetType, targetID, json.RawMessage(raw), now); err != nil {
		return fmt.Errorf("insert audit log: %w", err)
	}
	return nil
}

func reportTargetTable(targetType string) (string, bool) {
	switch targetType {
	case "USER":
		return "User", true
	case "POST":
		return "Post", true
	case "COMMENT":
		return "Comment", true
	case "COMMUNITY":
		return "Community", true
	case "EVENT":
		return "Event", true
	case "MESSAGE":
		return "Message", true
	default:
		return "", false
	}
}

type reportScanner interface {
	Scan(dest ...any) error
}

func scanReport(row reportScanner) (ReportView, error) {
	var report ReportView
	err := row.Scan(&report.ID, &report.ReporterID, &report.TargetType, &report.TargetID, &report.Reason,
		&report.Details, &report.Status, &report.ReviewedBy, &report.ReviewedAt, &report.Resolution,
		&report.CreatedAt, &report.UpdatedAt)
	return report, err
}

func scanReportRows(rows pgx.Rows) (ReportView, error) {
	return scanReport(rows)
}
