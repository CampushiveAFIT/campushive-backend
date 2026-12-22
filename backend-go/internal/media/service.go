package media

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"campus-hive/backend-go/internal/config"
	"campus-hive/backend-go/internal/database"
	"campus-hive/backend-go/internal/httpx"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

const assetColumns = `"id","ownerId","purpose","status","storageKey","outputKey","thumbnailKey","contentType","sizeBytes","width","height","durationMs","errorCode","uploadExpiresAt","uploadedAt","processingStartedAt","processingAttempts","readyAt","failedAt","deletedAt","purgeAfter","purgedAt","createdAt","updatedAt","uploadObjectDeletedAt"`

const assetColumnsM = `m."id",m."ownerId",m."purpose",m."status",m."storageKey",m."outputKey",m."thumbnailKey",m."contentType",m."sizeBytes",m."width",m."height",m."durationMs",m."errorCode",m."uploadExpiresAt",m."uploadedAt",m."processingStartedAt",m."processingAttempts",m."readyAt",m."failedAt",m."deletedAt",m."purgeAfter",m."purgedAt",m."createdAt",m."updatedAt",m."uploadObjectDeletedAt"`

const (
	maxActiveUploadCount = 5
	maxActiveUploadBytes = 200 * 1024 * 1024
)

type Asset struct {
	ID                    string
	OwnerID               string
	Purpose               string
	Status                string
	StorageKey            string
	OutputKey             *string
	ThumbnailKey          *string
	ContentType           *string
	SizeBytes             int64
	Width                 *int
	Height                *int
	DurationMs            *int
	ErrorCode             *string
	UploadExpiresAt       time.Time
	UploadedAt            *time.Time
	ProcessingStartedAt   *time.Time
	ProcessingAttempts    int
	ReadyAt               *time.Time
	FailedAt              *time.Time
	DeletedAt             *time.Time
	PurgeAfter            *time.Time
	PurgedAt              *time.Time
	CreatedAt             time.Time
	UpdatedAt             time.Time
	UploadObjectDeletedAt *time.Time
}

type GrantView struct {
	UploadID    string            `json:"uploadId"`
	StorageKey  string            `json:"storageKey"`
	UploadURL   string            `json:"uploadUrl"`
	Method      string            `json:"method"`
	Headers     map[string]string `json:"headers"`
	ExpiresAt   time.Time         `json:"expiresAt"`
	MaxBytes    int64             `json:"maxBytes"`
	Purpose     string            `json:"purpose"`
	ContentType string            `json:"contentType"`
}

type UploadView struct {
	ID           string     `json:"id"`
	Purpose      string     `json:"purpose"`
	Status       string     `json:"status"`
	ContentType  *string    `json:"contentType,omitempty"`
	SizeBytes    int64      `json:"sizeBytes"`
	Width        *int       `json:"width,omitempty"`
	Height       *int       `json:"height,omitempty"`
	DurationMs   *int       `json:"durationMs,omitempty"`
	URL          string     `json:"url,omitempty"`
	ThumbnailURL string     `json:"thumbnailUrl,omitempty"`
	ErrorCode    *string    `json:"errorCode,omitempty"`
	CreatedAt    time.Time  `json:"createdAt"`
	UpdatedAt    time.Time  `json:"updatedAt"`
	ReadyAt      *time.Time `json:"readyAt,omitempty"`
}

type Service struct {
	db         *database.DB
	storage    Storage
	cfg        config.MediaCfg
	logger     *slog.Logger
	publicBase string
	now        func() time.Time
}

func NewService(db *database.DB, storage Storage, cfg config.MediaCfg, logger *slog.Logger) *Service {
	cfg = NormalizeSettings(cfg)
	if logger == nil {
		logger = slog.Default()
	}
	publicBase := strings.TrimRight(strings.TrimSpace(cfg.PublicBaseURL), "/")
	if publicBase == "" {
		publicBase = "http://localhost:3000/api/v1/media-files"
	}
	return &Service{
		db:         db,
		storage:    storage,
		cfg:        cfg,
		logger:     logger,
		publicBase: publicBase,
		now:        time.Now().UTC,
	}
}

func (s *Service) PublicBaseURL() string {
	return s.publicBase
}

func (s *Service) PublicURL(key string) string {
	if key == "" {
		return ""
	}
	return s.publicBase + "/" + key
}

func (s *Service) Config() config.MediaCfg {
	return s.cfg
}

func randomKey() (string, error) {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		return "", err
	}
	return hex.EncodeToString(raw), nil
}

func scanAsset(row interface{ Scan(...any) error }) (Asset, error) {
	var a Asset
	err := row.Scan(
		&a.ID, &a.OwnerID, &a.Purpose, &a.Status, &a.StorageKey, &a.OutputKey, &a.ThumbnailKey,
		&a.ContentType, &a.SizeBytes, &a.Width, &a.Height, &a.DurationMs, &a.ErrorCode,
		&a.UploadExpiresAt, &a.UploadedAt, &a.ProcessingStartedAt, &a.ProcessingAttempts,
		&a.ReadyAt, &a.FailedAt, &a.DeletedAt, &a.PurgeAfter, &a.PurgedAt, &a.CreatedAt, &a.UpdatedAt,
		&a.UploadObjectDeletedAt,
	)
	return a, err
}

func (s *Service) loadOwnedAsset(ctx context.Context, ownerID, id string) (Asset, error) {
	asset, err := scanAsset(s.db.Pool.QueryRow(ctx,
		`SELECT `+assetColumns+` FROM "MediaAsset" WHERE "id" = $1 AND "ownerId" = $2`, id, ownerID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Asset{}, httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "Upload not found.")
	}
	if err != nil {
		return Asset{}, fmt.Errorf("load media asset: %w", err)
	}
	return asset, nil
}

func (s *Service) requireActiveOwner(ctx context.Context, ownerID string) error {
	var active bool
	err := s.db.Pool.QueryRow(ctx, `SELECT "isActive" FROM "User" WHERE "id" = $1`, ownerID).Scan(&active)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
		return httpx.Forbidden("Account is not active.")
	}
	if err != nil {
		return fmt.Errorf("check active account: %w", err)
	}
	return nil
}

func (s *Service) CreateUpload(ctx context.Context, ownerID, purposeInput, contentType string, sizeBytes int64, baseURL string) (GrantView, error) {
	if s.storage == nil {
		return GrantView{}, httpx.Internal(errors.New("media storage is not configured"))
	}
	purpose, contentType, maxBytes, err := validateUploadRequest(purposeInput, contentType, sizeBytes, s.cfg)
	if err != nil {
		return GrantView{}, httpx.ValidationMessage(err.Error())
	}
	key, err := randomKey()
	if err != nil {
		return GrantView{}, fmt.Errorf("generate media storage key: %w", err)
	}
	assetID := uuid.NewString()
	now := s.now()
	expiresAt := now.Add(time.Duration(s.cfg.UploadTTLSec) * time.Second)
	uploadLimit := sizeBytes
	if uploadLimit > maxBytes {
		uploadLimit = maxBytes
	}
	var grant UploadGrant
	err = s.db.InTx(ctx, func(tx pgx.Tx) error {
		var active bool
		err := tx.QueryRow(ctx, `SELECT "isActive" FROM "User" WHERE "id" = $1 FOR UPDATE`, ownerID).Scan(&active)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && !active) {
			return httpx.Forbidden("Account is not active.")
		}
		if err != nil {
			return fmt.Errorf("check active account for upload: %w", err)
		}

		var activeCount int
		var activeBytes int64
		if err := tx.QueryRow(ctx, `
			SELECT COUNT(*) FILTER (
				WHERE "status" = 'PROCESSING' OR
				      ("status" = 'PENDING_UPLOAD' AND "uploadExpiresAt" > $2)
			), COALESCE(SUM("sizeBytes") FILTER (
				WHERE "status" = 'PROCESSING' OR "uploadObjectDeletedAt" IS NULL
			), 0)
			FROM "MediaAsset"
			WHERE "ownerId" = $1
			`,
			ownerID, now).
			Scan(&activeCount, &activeBytes); err != nil {
			return fmt.Errorf("check active upload quota: %w", err)
		}
		if activeCount >= maxActiveUploadCount || activeBytes > maxActiveUploadBytes-sizeBytes {
			return httpx.TooManyRequests("Too many active uploads. Please wait for existing uploads to finish.")
		}

		if _, err := tx.Exec(ctx, `
			INSERT INTO "MediaAsset" ("id","ownerId","purpose","status","storageKey","contentType","sizeBytes","uploadExpiresAt","createdAt","updatedAt")
			VALUES ($1,$2,$3,'PENDING_UPLOAD',$4,$5,$6,$7,$8,$8)`,
			assetID, ownerID, purpose, key, contentType, sizeBytes, expiresAt, now); err != nil {
			return fmt.Errorf("create media upload: %w", err)
		}
		grant, err = s.storage.PresignPut(ctx, PresignPutRequest{
			Key:         key,
			ContentType: contentType,
			MaxBytes:    uploadLimit,
			ExpiresAt:   expiresAt,
			BaseURL:     baseURL,
		})
		if err != nil {
			return fmt.Errorf("presign media upload: %w", err)
		}
		return nil
	})
	if err != nil {
		return GrantView{}, err
	}
	writeMediaAudit(ctx, s.db, ownerID, "MEDIA_UPLOAD_GRANTED", assetID, map[string]any{
		"purpose": purpose, "contentType": contentType, "sizeBytes": sizeBytes,
	}, s.logger)
	return GrantView{
		UploadID:    assetID,
		StorageKey:  key,
		UploadURL:   grant.URL,
		Method:      grant.Method,
		Headers:     grant.Headers,
		ExpiresAt:   grant.ExpiresAt,
		MaxBytes:    uploadLimit,
		Purpose:     purpose,
		ContentType: contentType,
	}, nil
}

func (s *Service) CompleteUpload(ctx context.Context, ownerID, uploadID string) (UploadView, error) {
	if s.storage == nil {
		return UploadView{}, httpx.Internal(errors.New("media storage is not configured"))
	}
	if _, err := uuid.Parse(uploadID); err != nil {
		return UploadView{}, httpx.ValidationMessage("uploadId must be a UUID.")
	}
	if err := s.requireActiveOwner(ctx, ownerID); err != nil {
		return UploadView{}, err
	}
	asset, err := s.loadOwnedAsset(ctx, ownerID, uploadID)
	if err != nil {
		return UploadView{}, err
	}
	if asset.Status != "PENDING_UPLOAD" {
		if asset.Status == "FAILED" {
			return s.view(asset), nil
		}
		return s.view(asset), nil
	}
	now := s.now()
	if !now.Before(asset.UploadExpiresAt) {
		_, _ = s.db.Pool.Exec(ctx, `
			UPDATE "MediaAsset" SET "status"='FAILED', "errorCode"='UPLOAD_EXPIRED', "failedAt"=$2, "updatedAt"=$2
			WHERE "id"=$1 AND "status"='PENDING_UPLOAD'`, asset.ID, now)
		_ = s.storage.Delete(context.Background(), asset.StorageKey)
		writeMediaAudit(ctx, s.db, ownerID, "MEDIA_UPLOAD_EXPIRED", asset.ID, map[string]any{"purpose": asset.Purpose}, s.logger)
		return UploadView{}, httpx.NewError(http.StatusGone, httpx.CodeExpiredToken, "Upload grant has expired.")
	}
	info, err := s.storage.Stat(ctx, asset.StorageKey)
	if errors.Is(err, ErrObjectNotFound) {
		return UploadView{}, httpx.ValidationMessage("Upload has not been received.")
	}
	if err != nil {
		return UploadView{}, fmt.Errorf("stat uploaded media: %w", err)
	}
	maxBytes := maxBytesForPurpose(asset.Purpose, s.cfg)
	if asset.SizeBytes > 0 && asset.SizeBytes < maxBytes {
		maxBytes = asset.SizeBytes
	}
	validationErr := error(nil)
	if info.Size <= 0 || info.Size > maxBytes {
		validationErr = fmt.Errorf("Uploaded file size is outside the allowed range.")
	}
	detectedType := strings.ToLower(strings.TrimSpace(assetTypeOrEmpty(asset.ContentType)))
	width, height := (*int)(nil), (*int)(nil)
	if validationErr == nil && asset.Purpose != PurposePostVideo {
		reader, openErr := s.storage.Open(ctx, asset.StorageKey)
		if openErr != nil {
			return UploadView{}, fmt.Errorf("open uploaded image: %w", openErr)
		}
		data, readErr := readLimited(reader, maxBytes)
		_ = reader.Close()
		if readErr != nil {
			validationErr = fmt.Errorf("Uploaded file could not be read safely.")
		} else if imageInfo, inspectErr := inspectImage(data, s.cfg); inspectErr != nil {
			validationErr = inspectErr
		} else {
			detectedType = imageInfo.ContentType
			w, h := imageInfo.Width, imageInfo.Height
			width, height = &w, &h
		}
	}
	if validationErr == nil && detectedType != normalizeContentType(assetTypeOrEmpty(asset.ContentType)) {
		validationErr = fmt.Errorf("file content does not match the declared contentType")
	}
	if validationErr == nil && asset.Purpose == PurposePostVideo {
		reader, openErr := s.storage.Open(ctx, asset.StorageKey)
		if openErr != nil {
			return UploadView{}, fmt.Errorf("open uploaded video: %w", openErr)
		}
		head, readErr := readLimited(reader, 64)
		_ = reader.Close()
		if readErr != nil {
			validationErr = fmt.Errorf("Uploaded file could not be read safely.")
		} else if err := inspectVideoSignature(head, detectedType); err != nil {
			validationErr = err
		}
	}
	if validationErr != nil {
		errorCode := "INVALID_MEDIA"
		_, _ = s.db.Pool.Exec(ctx, `
			UPDATE "MediaAsset" SET "status"='FAILED', "errorCode"=$2, "failedAt"=$3, "updatedAt"=$3
			WHERE "id"=$1 AND "status"='PENDING_UPLOAD'`, asset.ID, errorCode, now)
		writeMediaAudit(ctx, s.db, ownerID, "MEDIA_UPLOAD_REJECTED", asset.ID, map[string]any{"purpose": asset.Purpose}, s.logger)
		return UploadView{}, httpx.ValidationMessage(validationErr.Error())
	}
	updated, err := scanAsset(s.db.Pool.QueryRow(ctx, `
		UPDATE "MediaAsset"
		SET "status"='PROCESSING', "contentType"=$2, "sizeBytes"=$3, "width"=$4, "height"=$5,
		    "uploadedAt"=$6, "processingStartedAt"=NULL, "updatedAt"=$6
		WHERE "id"=$1 AND "ownerId"=$7 AND "status"='PENDING_UPLOAD'
		RETURNING `+assetColumns,
		asset.ID, detectedType, info.Size, width, height, now, ownerID))
	if errors.Is(err, pgx.ErrNoRows) {
		current, loadErr := s.loadOwnedAsset(ctx, ownerID, asset.ID)
		if loadErr != nil {
			return UploadView{}, loadErr
		}
		return s.view(current), nil
	}
	if err != nil {
		return UploadView{}, fmt.Errorf("queue media processing: %w", err)
	}
	writeMediaAudit(ctx, s.db, ownerID, "MEDIA_UPLOAD_COMPLETED", updated.ID, map[string]any{
		"purpose": updated.Purpose, "contentType": detectedType, "sizeBytes": info.Size,
	}, s.logger)
	return s.view(updated), nil
}

func assetTypeOrEmpty(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func (s *Service) GetUpload(ctx context.Context, ownerID, uploadID string) (UploadView, error) {
	if _, err := uuid.Parse(uploadID); err != nil {
		return UploadView{}, httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "Upload not found.")
	}
	asset, err := s.loadOwnedAsset(ctx, ownerID, uploadID)
	if err != nil {
		return UploadView{}, err
	}
	return s.view(asset), nil
}

func (s *Service) DeleteUpload(ctx context.Context, ownerID, uploadID string) (UploadView, error) {
	if _, err := uuid.Parse(uploadID); err != nil {
		return UploadView{}, httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "Upload not found.")
	}
	if err := s.requireActiveOwner(ctx, ownerID); err != nil {
		return UploadView{}, err
	}
	asset, err := s.loadOwnedAsset(ctx, ownerID, uploadID)
	if err != nil {
		return UploadView{}, err
	}
	if asset.Status == "DELETED" {
		return s.view(asset), nil
	}
	if asset.Status == "READY" {
		var inUse bool
		if err := s.db.Pool.QueryRow(ctx, `
			SELECT EXISTS(SELECT 1 FROM "User" WHERE "avatarMediaId" = $1)
			    OR EXISTS(SELECT 1 FROM "PostMedia" WHERE "mediaId" = $1)`, asset.ID).Scan(&inUse); err != nil {
			return UploadView{}, fmt.Errorf("check media references: %w", err)
		}
		if inUse {
			return UploadView{}, httpx.NewError(http.StatusConflict, httpx.CodeConflict, "Media is currently in use.")
		}
	}
	now := s.now()
	updated, err := scanAsset(s.db.Pool.QueryRow(ctx, `
		UPDATE "MediaAsset" SET "status"='DELETED', "deletedAt"=COALESCE("deletedAt",$2),
		    "purgeAfter"=GREATEST(COALESCE("purgeAfter",$3), "uploadExpiresAt"), "updatedAt"=$2
		WHERE "id"=$1 AND "ownerId"=$4 AND "status" <> 'DELETED'
		RETURNING `+assetColumns,
		asset.ID, now, now.Add(time.Duration(s.cfg.CleanupRetentionSec)*time.Second), ownerID))
	if errors.Is(err, pgx.ErrNoRows) {
		current, loadErr := s.loadOwnedAsset(ctx, ownerID, asset.ID)
		if loadErr != nil {
			return UploadView{}, loadErr
		}
		return s.view(current), nil
	}
	if err != nil {
		return UploadView{}, fmt.Errorf("delete media upload: %w", err)
	}
	writeMediaAudit(ctx, s.db, ownerID, "MEDIA_UPLOAD_DELETED", updated.ID, map[string]any{"purpose": updated.Purpose}, s.logger)
	return s.view(updated), nil
}

func (s *Service) view(asset Asset) UploadView {
	view := UploadView{
		ID:          asset.ID,
		Purpose:     asset.Purpose,
		Status:      asset.Status,
		ContentType: asset.ContentType,
		SizeBytes:   asset.SizeBytes,
		Width:       asset.Width,
		Height:      asset.Height,
		DurationMs:  asset.DurationMs,
		ErrorCode:   asset.ErrorCode,
		CreatedAt:   asset.CreatedAt,
		UpdatedAt:   asset.UpdatedAt,
		ReadyAt:     asset.ReadyAt,
	}
	if asset.Status == "READY" {
		if asset.OutputKey != nil {
			view.URL = s.assetURL(asset, *asset.OutputKey)
		}
		if asset.ThumbnailKey != nil {
			view.ThumbnailURL = s.assetURL(asset, *asset.ThumbnailKey)
		}
	}
	return view
}

func (s *Service) assetURL(asset Asset, key string) string {
	if asset.Purpose == PurposeAvatar {
		return s.PublicURL(key)
	}
	return SignedURL(s.publicBase, key, s.cfg.SigningSecret, s.now().Add(SignedURLTTL))
}

type PublicFile struct {
	Key         string
	ContentType string
	Size        int64
	Public      bool
}

func (s *Service) PublicFile(ctx context.Context, key string) (PublicFile, error) {
	if err := ValidateStorageKey(key); err != nil {
		return PublicFile{}, httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "Media not found.")
	}
	var contentType string
	var size int64
	var public bool
	err := s.db.Pool.QueryRow(ctx, `
		SELECT CASE
		         WHEN "thumbnailKey" = $1 OR ("outputKey" = $1 AND "purpose" <> 'POST_VIDEO') THEN 'image/jpeg'
		         ELSE COALESCE("contentType", 'application/octet-stream')
		       END,
		       a."sizeBytes",
		       a."purpose" = 'AVATAR' OR EXISTS (
		         SELECT 1
		         FROM "PostMedia" pm
		         JOIN "Post" p ON p."id" = pm."postId"
		         WHERE pm."mediaId" = a."id" AND p."visibility" = 'PUBLIC' AND p."deletedAt" IS NULL
		       )
		FROM "MediaAsset" a
		WHERE (a."outputKey" = $1 OR a."thumbnailKey" = $1) AND a."status" = 'READY' AND a."purgedAt" IS NULL
		LIMIT 1`, key).Scan(&contentType, &size, &public)
	if errors.Is(err, pgx.ErrNoRows) {
		return PublicFile{}, httpx.NewError(http.StatusNotFound, httpx.CodeNotFound, "Media not found.")
	}
	if err != nil {
		return PublicFile{}, fmt.Errorf("load public media: %w", err)
	}
	return PublicFile{Key: key, ContentType: contentType, Size: size, Public: public}, nil
}

func (s *Service) Storage() Storage {
	return s.storage
}

// ScheduleDeleteTx marks a media asset for delayed object cleanup.
func ScheduleDeleteTx(ctx context.Context, tx pgx.Tx, assetID string, now time.Time, retention time.Duration) error {
	if assetID == "" {
		return nil
	}
	purgeAfter := now.Add(retention)
	_, err := tx.Exec(ctx, `
		UPDATE "MediaAsset"
		SET "status"='DELETED', "deletedAt"=COALESCE("deletedAt",$2), "purgeAfter"=GREATEST(COALESCE("purgeAfter",$3), "uploadExpiresAt"), "updatedAt"=$2
		WHERE "id"=$1 AND "status" <> 'DELETED'`, assetID, now, purgeAfter)
	if err != nil {
		return fmt.Errorf("schedule media deletion: %w", err)
	}
	return nil
}
