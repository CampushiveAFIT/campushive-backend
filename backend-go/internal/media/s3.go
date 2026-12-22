package media

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"campus-hive/backend-go/internal/config"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type S3 struct {
	client *minio.Client
	bucket string
}

func NewS3(cfg config.S3Cfg) (*S3, error) {
	endpoint := strings.TrimSpace(cfg.Endpoint)
	if endpoint == "" || cfg.Bucket == "" || cfg.AccessKey == "" || cfg.SecretKey == "" {
		return nil, fmt.Errorf("s3 endpoint, bucket, access key and secret key are required")
	}
	secure := true
	host := endpoint
	if strings.Contains(endpoint, "://") {
		parsed, err := url.Parse(endpoint)
		if err != nil || parsed.Host == "" || (parsed.Scheme != "https" && parsed.Scheme != "http") ||
			parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" ||
			(parsed.Path != "" && parsed.Path != "/") {
			return nil, fmt.Errorf("invalid S3_ENDPOINT")
		}
		if cfg.RequireTLS && parsed.Scheme != "https" {
			return nil, fmt.Errorf("S3_ENDPOINT must use HTTPS in production")
		}
		host = parsed.Host
		secure = parsed.Scheme == "https"
	} else if cfg.RequireTLS {
		return nil, fmt.Errorf("S3_ENDPOINT must use an explicit HTTPS URL in production")
	}
	lookup := minio.BucketLookupAuto
	if cfg.ForcePathStyle {
		lookup = minio.BucketLookupPath
	}
	bucket := strings.Trim(cfg.Bucket, "/")
	client, err := minio.New(host, &minio.Options{
		Creds:        credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure:       secure,
		Region:       strings.TrimSpace(cfg.Region),
		BucketLookup: lookup,
	})
	if err != nil {
		return nil, fmt.Errorf("create S3 client: %w", err)
	}
	return &S3{client: client, bucket: bucket}, nil
}

func (s *S3) PresignPut(ctx context.Context, req PresignPutRequest) (UploadGrant, error) {
	if err := ValidateStorageKey(req.Key); err != nil {
		return UploadGrant{}, err
	}
	expires := time.Until(req.ExpiresAt)
	if expires <= 0 {
		return UploadGrant{}, fmt.Errorf("upload grant expiry must be in the future")
	}
	headers := http.Header{}
	headers.Set("Content-Type", req.ContentType)
	headers.Set("Content-Length", strconv.FormatInt(req.MaxBytes, 10))
	headers.Set("If-None-Match", "*")
	signed, err := s.client.PresignHeader(ctx, http.MethodPut, s.bucket, req.Key, expires, nil, headers)
	if err != nil {
		return UploadGrant{}, fmt.Errorf("presign S3 upload: %w", err)
	}
	return UploadGrant{
		URL:    signed.String(),
		Method: http.MethodPut,
		Headers: map[string]string{
			"Content-Type":  req.ContentType,
			"If-None-Match": "*",
		},
		ExpiresAt: req.ExpiresAt,
	}, nil
}

func (s *S3) Stat(ctx context.Context, key string) (ObjectInfo, error) {
	if err := ValidateStorageKey(key); err != nil {
		return ObjectInfo{}, err
	}
	info, err := s.client.StatObject(ctx, s.bucket, key, minio.StatObjectOptions{})
	if err != nil {
		if isS3NotFound(err) {
			return ObjectInfo{}, ErrObjectNotFound
		}
		return ObjectInfo{}, fmt.Errorf("stat S3 object: %w", err)
	}
	return ObjectInfo{Size: info.Size, ContentType: info.ContentType}, nil
}

func (s *S3) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	if err := ValidateStorageKey(key); err != nil {
		return nil, err
	}
	object, err := s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		if isS3NotFound(err) {
			return nil, ErrObjectNotFound
		}
		return nil, fmt.Errorf("open S3 object: %w", err)
	}
	if _, err := object.Stat(); err != nil {
		_ = object.Close()
		if isS3NotFound(err) {
			return nil, ErrObjectNotFound
		}
		return nil, fmt.Errorf("open S3 object metadata: %w", err)
	}
	return object, nil
}

func (s *S3) Put(ctx context.Context, key string, reader io.Reader, size int64, contentType string) error {
	if err := ValidateStorageKey(key); err != nil {
		return err
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	_, err := s.client.PutObject(ctx, s.bucket, key, reader, size, minio.PutObjectOptions{
		ContentType: contentType,
	})
	if err != nil {
		return fmt.Errorf("put S3 object: %w", err)
	}
	return nil
}

func (s *S3) Delete(ctx context.Context, key string) error {
	if err := ValidateStorageKey(key); err != nil {
		return err
	}
	if err := s.client.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{}); err != nil {
		if isS3NotFound(err) {
			return nil
		}
		return fmt.Errorf("delete S3 object: %w", err)
	}
	return nil
}

func isS3NotFound(err error) bool {
	response := minio.ToErrorResponse(err)
	switch response.Code {
	case "NoSuchKey", "NoSuchBucket", "NotFound":
		return true
	}
	return response.StatusCode == http.StatusNotFound
}
