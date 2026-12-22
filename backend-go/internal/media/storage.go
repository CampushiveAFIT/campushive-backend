package media

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"campus-hive/backend-go/internal/config"
)

var (
	ErrObjectNotFound = errors.New("media object not found")
	ErrObjectExists   = errors.New("media object already exists")
	ErrInvalidKey     = errors.New("invalid media object key")
	ErrInvalidUpload  = errors.New("invalid media upload")
)

type ObjectInfo struct {
	Size        int64
	ContentType string
}

type PresignPutRequest struct {
	Key         string
	ContentType string
	MaxBytes    int64
	ExpiresAt   time.Time
	BaseURL     string
}

type UploadGrant struct {
	URL       string
	Method    string
	Headers   map[string]string
	ExpiresAt time.Time
}

type Storage interface {
	PresignPut(ctx context.Context, req PresignPutRequest) (UploadGrant, error)
	Stat(ctx context.Context, key string) (ObjectInfo, error)
	Open(ctx context.Context, key string) (io.ReadCloser, error)
	Put(ctx context.Context, key string, reader io.Reader, size int64, contentType string) error
	Delete(ctx context.Context, key string) error
}

func NewStorage(cfg config.MediaCfg) (Storage, error) {
	switch strings.ToLower(strings.TrimSpace(cfg.Driver)) {
	case "", "local":
		return NewLocal(cfg.LocalDir, cfg.SigningSecret), nil
	case "s3":
		return NewS3(cfg.S3)
	default:
		return nil, fmt.Errorf("unsupported media storage driver %q", cfg.Driver)
	}
}
