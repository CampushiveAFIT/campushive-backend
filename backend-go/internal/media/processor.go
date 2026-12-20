package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"time"

	"campus-hive/backend-go/internal/config"
	"campus-hive/backend-go/internal/database"

	"github.com/jackc/pgx/v5"
)

type Processor struct {
	db      *database.DB
	storage Storage
	cfg     config.MediaCfg
	logger  *slog.Logger
	now     func() time.Time
}

func NewProcessor(db *database.DB, storage Storage, cfg config.MediaCfg, logger *slog.Logger) *Processor {
	cfg = NormalizeSettings(cfg)
	if logger == nil {
		logger = slog.Default()
	}
	return &Processor{db: db, storage: storage, cfg: cfg, logger: logger, now: time.Now().UTC}
}

func (p *Processor) Run(ctx context.Context, processInterval time.Duration) {
	if processInterval <= 0 {
		processInterval = time.Second
	}
	sweepEvery := p.cfg.SweepIntervalSec
	if sweepEvery < 1 {
		sweepEvery = 1
	}
	ticksPerSweep := sweepEvery
	if int(processInterval/time.Second) > 1 {
		ticksPerSweep = sweepEvery / int(processInterval/time.Second)
		if ticksPerSweep < 1 {
			ticksPerSweep = 1
		}
	}
	ticker := time.NewTicker(processInterval)
	defer ticker.Stop()
	tick := 0
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for {
				worked, err := p.ProcessNext(ctx)
				if err != nil {
					p.logger.Error("media processing failed", "error", err.Error())
					break
				}
				if !worked {
					break
				}
			}
			tick++
			if tick%ticksPerSweep == 0 {
				if err := p.Sweep(ctx); err != nil {
					p.logger.Error("media cleanup sweep failed", "error", err.Error())
				}
			}
		}
	}
}

func assetOutputKey(assetID string) string {
	return "o" + strings.ReplaceAll(assetID, "-", "")
}

func assetThumbKey(assetID string) string {
	return "t" + strings.ReplaceAll(assetID, "-", "")
}

func (p *Processor) deleteAssetObjects(ctx context.Context, asset Asset) {
	keys := []string{asset.StorageKey, assetOutputKey(asset.ID), assetThumbKey(asset.ID)}
	if asset.OutputKey != nil {
		keys = append(keys, *asset.OutputKey)
	}
	if asset.ThumbnailKey != nil {
		keys = append(keys, *asset.ThumbnailKey)
	}
	seen := map[string]bool{}
	for _, key := range keys {
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		if err := p.storage.Delete(ctx, key); err != nil && !errors.Is(err, ErrObjectNotFound) {
			p.logger.Warn("failed to delete media object", "mediaId", asset.ID, "error", err.Error())
		}
	}
}

func (p *Processor) deleteDerivedObjects(ctx context.Context, asset Asset) {
	keys := []string{assetOutputKey(asset.ID), assetThumbKey(asset.ID)}
	if asset.OutputKey != nil {
		keys = append(keys, *asset.OutputKey)
	}
	if asset.ThumbnailKey != nil {
		keys = append(keys, *asset.ThumbnailKey)
	}
	seen := map[string]bool{}
	for _, key := range keys {
		if key == "" || seen[key] {
			continue
		}
		seen[key] = true
		if err := p.storage.Delete(ctx, key); err != nil && !errors.Is(err, ErrObjectNotFound) {
			p.logger.Warn("failed to delete derived media object", "mediaId", asset.ID, "error", err.Error())
		}
	}
}

func (p *Processor) purgeUploadObject(ctx context.Context, asset Asset) error {
	err := p.storage.Delete(ctx, asset.StorageKey)
	if err != nil && !errors.Is(err, ErrObjectNotFound) {
		return fmt.Errorf("delete upload object %s: %w", asset.ID, err)
	}
	if _, err := p.db.Pool.Exec(ctx, `
		UPDATE "MediaAsset"
		SET "uploadObjectDeletedAt"=$2, "updatedAt"=$2
		WHERE "id"=$1 AND "uploadObjectDeletedAt" IS NULL`, asset.ID, p.now()); err != nil {
		return fmt.Errorf("mark upload object deleted %s: %w", asset.ID, err)
	}
	return nil
}

func (p *Processor) ProcessNext(ctx context.Context) (bool, error) {
	if p.storage == nil {
		return false, errors.New("media storage is not configured")
	}
	now := p.now()
	staleBefore := now.Add(-5 * time.Minute)
	asset, err := scanAsset(p.db.Pool.QueryRow(ctx, `
		WITH candidate AS (
			SELECT "id" FROM "MediaAsset"
			WHERE "status" = 'PROCESSING'
			  AND ("processingStartedAt" IS NULL OR "processingStartedAt" < $2)
			  AND "processingAttempts" < 3
			ORDER BY "updatedAt" ASC
			FOR UPDATE SKIP LOCKED
			LIMIT 1
		)
		UPDATE "MediaAsset" m
		SET "processingStartedAt" = $1,
		    "processingAttempts" = m."processingAttempts" + 1,
		    "updatedAt" = $1
		FROM candidate
		WHERE m."id" = candidate."id"
		RETURNING `+assetColumnsM, now, staleBefore))
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("claim media processing job: %w", err)
	}
	if err := p.processAsset(ctx, asset, now); err != nil {
		p.logger.Error("media asset processing failed", "mediaId", asset.ID, "error", err.Error())
		failureNow := p.now()
		_, failErr := p.db.Pool.Exec(ctx, `
			UPDATE "MediaAsset"
			SET "status"='FAILED', "errorCode"='PROCESSING_FAILED', "failedAt"=$2,
			    "processingStartedAt"=NULL, "updatedAt"=$2
			WHERE "id"=$1 AND "status"='PROCESSING'`, asset.ID, failureNow)
		if failErr != nil {
			return true, fmt.Errorf("mark media processing failed: %w", failErr)
		}
		writeMediaAudit(ctx, p.db, asset.OwnerID, "MEDIA_PROCESSING_FAILED", asset.ID, map[string]any{"purpose": asset.Purpose}, p.logger)
		p.deleteDerivedObjects(context.Background(), asset)
		return true, nil
	}
	return true, nil
}

func (p *Processor) processAsset(ctx context.Context, asset Asset, now time.Time) error {
	if asset.Purpose == PurposePostVideo {
		return p.processVideo(ctx, asset, now)
	}
	return p.processStillImage(ctx, asset, now)
}

func (p *Processor) processStillImage(ctx context.Context, asset Asset, now time.Time) error {
	maxBytes := maxBytesForPurpose(asset.Purpose, p.cfg)
	reader, err := p.storage.Open(ctx, asset.StorageKey)
	if err != nil {
		return fmt.Errorf("open original image: %w", err)
	}
	data, err := readLimited(reader, maxBytes)
	_ = reader.Close()
	if err != nil {
		return fmt.Errorf("read original image: %w", err)
	}
	processed, err := processImage(data, asset.Purpose, p.cfg)
	if err != nil {
		return err
	}
	outputKey := assetOutputKey(asset.ID)
	thumbKey := assetThumbKey(asset.ID)
	_ = p.storage.Delete(ctx, outputKey)
	_ = p.storage.Delete(ctx, thumbKey)
	if err := p.storage.Put(ctx, outputKey, bytes.NewReader(processed.Output), int64(len(processed.Output)), ContentTypeJPEG); err != nil {
		return fmt.Errorf("store normalized image: %w", err)
	}
	cleanupOutput := true
	defer func() {
		if cleanupOutput {
			_ = p.storage.Delete(context.Background(), outputKey)
			_ = p.storage.Delete(context.Background(), thumbKey)
		}
	}()
	if err := p.storage.Put(ctx, thumbKey, bytes.NewReader(processed.Thumbnail), int64(len(processed.Thumbnail)), ContentTypeJPEG); err != nil {
		return fmt.Errorf("store image thumbnail: %w", err)
	}
	return p.finalizeAsset(ctx, asset, now, outputKey, &thumbKey, ContentTypeJPEG, &processed.Width, &processed.Height, nil, &cleanupOutput)
}

func (p *Processor) processVideo(ctx context.Context, asset Asset, now time.Time) error {
	contentType := normalizeContentType(assetTypeOrEmpty(asset.ContentType))
	if contentType == "" {
		contentType = ContentTypeMP4
	}
	var width, height, duration *int
	if contentType == ContentTypeMP4 || contentType == ContentTypeMOV {
		reader, err := p.storage.Open(ctx, asset.StorageKey)
		if err == nil {
			w, h, d, ok := inspectMP4Metadata(io.LimitReader(reader, asset.SizeBytes+1))
			_ = reader.Close()
			if ok {
				if w > 0 {
					width = &w
				}
				if h > 0 {
					height = &h
				}
				if d >= 0 && d < 24*60*60*1000 {
					duration = &d
				}
			}
		}
	}
	outputKey := assetOutputKey(asset.ID)
	_ = p.storage.Delete(ctx, outputKey)
	reader, err := p.storage.Open(ctx, asset.StorageKey)
	if err != nil {
		return fmt.Errorf("open original video: %w", err)
	}
	putErr := p.storage.Put(ctx, outputKey, reader, asset.SizeBytes, contentType)
	_ = reader.Close()
	if putErr != nil {
		_ = p.storage.Delete(context.Background(), outputKey)
		return fmt.Errorf("store published video: %w", putErr)
	}
	cleanupOutput := true
	defer func() {
		if cleanupOutput {
			_ = p.storage.Delete(context.Background(), outputKey)
		}
	}()
	return p.finalizeAsset(ctx, asset, now, outputKey, nil, contentType, width, height, duration, &cleanupOutput)
}

func (p *Processor) finalizeAsset(ctx context.Context, asset Asset, now time.Time, outputKey string, thumbKey *string,
	contentType string, width, height, duration *int, cleanupOutput *bool) error {
	finalized, err := scanAsset(p.db.Pool.QueryRow(ctx, `
		UPDATE "MediaAsset"
		SET "status"='READY', "outputKey"=$2, "thumbnailKey"=$3, "contentType"=$4,
		    "width"=$5, "height"=$6, "durationMs"=$7, "processingStartedAt"=NULL,
		    "readyAt"=$8, "updatedAt"=$8, "errorCode"=NULL
		WHERE "id"=$1 AND "status"='PROCESSING'
		RETURNING `+assetColumns,
		asset.ID, outputKey, thumbKey, contentType, width, height, duration, now))
	if errors.Is(err, pgx.ErrNoRows) {
		current, loadErr := scanAsset(p.db.Pool.QueryRow(ctx, `SELECT `+assetColumns+` FROM "MediaAsset" WHERE "id"=$1`, asset.ID))
		if loadErr == nil && current.Status == "DELETED" {
			return nil
		}
		if loadErr != nil && !errors.Is(loadErr, pgx.ErrNoRows) {
			return fmt.Errorf("reload media after finalize: %w", loadErr)
		}
		return errors.New("media was no longer processing when finalization completed")
	}
	if err != nil {
		return fmt.Errorf("finalize media asset: %w", err)
	}
	*cleanupOutput = false
	writeMediaAudit(ctx, p.db, finalized.OwnerID, "MEDIA_PROCESSED", finalized.ID, map[string]any{
		"purpose": finalized.Purpose, "contentType": contentType,
	}, p.logger)
	_ = finalized
	return nil
}

func (p *Processor) Sweep(ctx context.Context) error {
	now := p.now()
	var problems []error
	if p.storage != nil && p.db != nil {
		expiredRows, err := p.db.Pool.Query(ctx, `
			UPDATE "MediaAsset"
			SET "status"='FAILED', "errorCode"='UPLOAD_EXPIRED', "failedAt"=$2, "updatedAt"=$2
			WHERE "status"='PENDING_UPLOAD' AND "uploadExpiresAt" <= $1
			RETURNING `+assetColumns, now, now)
		if err != nil {
			problems = append(problems, fmt.Errorf("expire pending uploads: %w", err))
		} else {
			var expired []Asset
			for expiredRows.Next() {
				asset, scanErr := scanAsset(expiredRows)
				if scanErr != nil {
					problems = append(problems, scanErr)
					break
				}
				expired = append(expired, asset)
			}
			expiredRows.Close()
			for _, asset := range expired {
				p.deleteDerivedObjects(ctx, asset)
				if err := p.purgeUploadObject(ctx, asset); err != nil {
					problems = append(problems, err)
				}
			}
		}
		staleBefore := now.Add(-5 * time.Minute)
		staleRows, staleErr := p.db.Pool.Query(ctx, `
			UPDATE "MediaAsset"
			SET "status"='FAILED', "errorCode"='PROCESSING_TIMEOUT', "failedAt"=$2,
			    "processingStartedAt"=NULL, "updatedAt"=$2
			WHERE "status"='PROCESSING' AND "processingAttempts" >= 3 AND "processingStartedAt" < $1
			RETURNING `+assetColumns, staleBefore, now)
		if staleErr != nil {
			problems = append(problems, fmt.Errorf("fail stale processing rows: %w", staleErr))
		} else {
			for staleRows.Next() {
				asset, scanErr := scanAsset(staleRows)
				if scanErr != nil {
					problems = append(problems, scanErr)
					break
				}
				p.deleteDerivedObjects(ctx, asset)
			}
			staleRows.Close()
		}
		sourceRows, sourceErr := p.db.Pool.Query(ctx, `
			SELECT `+assetColumns+` FROM "MediaAsset"
			WHERE "uploadExpiresAt" <= $1 AND "uploadObjectDeletedAt" IS NULL
			  AND "status" <> 'PROCESSING'
			ORDER BY "uploadExpiresAt" ASC LIMIT 100`, now)
		if sourceErr != nil {
			problems = append(problems, fmt.Errorf("list expired upload objects: %w", sourceErr))
		} else {
			var assets []Asset
			for sourceRows.Next() {
				asset, scanErr := scanAsset(sourceRows)
				if scanErr != nil {
					problems = append(problems, scanErr)
					break
				}
				assets = append(assets, asset)
			}
			if err := sourceRows.Err(); err != nil {
				problems = append(problems, fmt.Errorf("iterate expired upload objects: %w", err))
			}
			sourceRows.Close()
			for _, asset := range assets {
				if err := p.purgeUploadObject(ctx, asset); err != nil {
					problems = append(problems, err)
				}
			}
		}
		rows, err := p.db.Pool.Query(ctx, `
			SELECT `+assetColumns+` FROM "MediaAsset"
			WHERE "status"='DELETED' AND "purgeAfter" <= $1 AND "purgedAt" IS NULL
			ORDER BY "purgeAfter" ASC LIMIT 100`, now)
		if err != nil {
			problems = append(problems, fmt.Errorf("list media to purge: %w", err))
		} else {
			var assets []Asset
			for rows.Next() {
				asset, scanErr := scanAsset(rows)
				if scanErr != nil {
					problems = append(problems, scanErr)
					break
				}
				assets = append(assets, asset)
			}
			rows.Close()
			for _, asset := range assets {
				keys := []string{asset.StorageKey, assetOutputKey(asset.ID), assetThumbKey(asset.ID)}
				if asset.OutputKey != nil {
					keys = append(keys, *asset.OutputKey)
				}
				if asset.ThumbnailKey != nil {
					keys = append(keys, *asset.ThumbnailKey)
				}
				seen := map[string]bool{}
				purgeFailed := false
				for _, key := range keys {
					if key == "" || seen[key] {
						continue
					}
					seen[key] = true
					if delErr := p.storage.Delete(ctx, key); delErr != nil && !errors.Is(delErr, ErrObjectNotFound) {
						problems = append(problems, fmt.Errorf("purge media object: %w", delErr))
						purgeFailed = true
					}
				}
				if purgeFailed {
					continue
				}
				if _, updateErr := p.db.Pool.Exec(ctx, `
					UPDATE "MediaAsset" SET "purgedAt"=$2, "updatedAt"=$2
					WHERE "id"=$1 AND "status"='DELETED' AND "purgedAt" IS NULL`, asset.ID, now); updateErr != nil {
					problems = append(problems, fmt.Errorf("mark media purged: %w", updateErr))
				} else {
					writeMediaAudit(ctx, p.db, asset.OwnerID, "MEDIA_PURGED", asset.ID, nil, p.logger)
				}
			}
		}
	}
	return errors.Join(problems...)
}
