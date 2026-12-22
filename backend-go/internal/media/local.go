package media

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
)

var safeKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{16,96}$`)

type Local struct {
	root   string
	secret string
	now    func() time.Time
}

type localMeta struct {
	ContentType string `json:"contentType"`
	Size        int64  `json:"size"`
}

func NewLocal(root, secret string) *Local {
	if strings.TrimSpace(root) == "" {
		root = filepath.Join(os.TempDir(), "campus-hive-media")
	}
	if secret == "" {
		secret = "campus-hive-media-development-secret"
	}
	return &Local{root: root, secret: secret, now: time.Now().UTC}
}

func ValidateStorageKey(key string) error {
	if !safeKeyPattern.MatchString(key) {
		return ErrInvalidKey
	}
	return nil
}

func (s *Local) safePath(key string) (string, error) {
	if err := ValidateStorageKey(key); err != nil {
		return "", err
	}
	return filepath.Join(s.root, key), nil
}

func (s *Local) metaPath(key string) (string, error) {
	if err := ValidateStorageKey(key); err != nil {
		return "", err
	}
	return filepath.Join(s.root, ".meta", key+".json"), nil
}

func (s *Local) signature(key, contentType string, maxBytes int64, expires int64) string {
	mac := hmac.New(sha256.New, []byte(s.secret))
	fmt.Fprintf(mac, "PUT\n%s\n%d\n%s\n%d", key, expires, contentType, maxBytes)
	return hex.EncodeToString(mac.Sum(nil))
}

func (s *Local) PresignPut(_ context.Context, req PresignPutRequest) (UploadGrant, error) {
	if err := ValidateStorageKey(req.Key); err != nil {
		return UploadGrant{}, err
	}
	base := strings.TrimRight(strings.TrimSpace(req.BaseURL), "/")
	if base == "" {
		base = "http://localhost:3000/api/v1"
	}
	expires := req.ExpiresAt.Unix()
	sig := s.signature(req.Key, req.ContentType, req.MaxBytes, expires)
	query := url.Values{}
	query.Set("expires", strconv.FormatInt(expires, 10))
	query.Set("contentType", req.ContentType)
	query.Set("maxBytes", strconv.FormatInt(req.MaxBytes, 10))
	query.Set("signature", sig)
	return UploadGrant{
		URL:       base + "/media-storage/" + url.PathEscape(req.Key) + "?" + query.Encode(),
		Method:    http.MethodPut,
		Headers:   map[string]string{"Content-Type": req.ContentType},
		ExpiresAt: req.ExpiresAt,
	}, nil
}

func (s *Local) HandleUpload(w http.ResponseWriter, r *http.Request) {
	key := chi.URLParam(r, "key")
	if err := ValidateStorageKey(key); err != nil {
		http.Error(w, "invalid storage key", http.StatusBadRequest)
		return
	}
	if r.Method != http.MethodPut {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	query := r.URL.Query()
	expires, err := strconv.ParseInt(query.Get("expires"), 10, 64)
	if err != nil || expires < s.now().Unix() {
		http.Error(w, "upload grant has expired", http.StatusForbidden)
		return
	}
	contentType := strings.ToLower(strings.TrimSpace(query.Get("contentType")))
	maxBytes, err := strconv.ParseInt(query.Get("maxBytes"), 10, 64)
	if err != nil || maxBytes < 1 || maxBytes > 500*1024*1024 {
		http.Error(w, "invalid upload size", http.StatusBadRequest)
		return
	}
	actualSignature := query.Get("signature")
	expectedSignature := s.signature(key, contentType, maxBytes, expires)
	if len(actualSignature) != len(expectedSignature) || !hmac.Equal([]byte(actualSignature), []byte(expectedSignature)) {
		http.Error(w, "invalid upload signature", http.StatusForbidden)
		return
	}
	headerType := strings.ToLower(strings.TrimSpace(strings.Split(r.Header.Get("Content-Type"), ";")[0]))
	if headerType != contentType {
		http.Error(w, "content type does not match upload grant", http.StatusBadRequest)
		return
	}
	if r.ContentLength > maxBytes {
		http.Error(w, "upload exceeds maximum size", http.StatusRequestEntityTooLarge)
		return
	}
	reader := http.MaxBytesReader(w, r.Body, maxBytes)
	if err := s.Put(r.Context(), key, reader, -1, contentType); err != nil {
		var maxErr *http.MaxBytesError
		switch {
		case errors.Is(err, ErrObjectExists):
			http.Error(w, "object already exists", http.StatusConflict)
		case errors.Is(err, ErrInvalidUpload), errors.As(err, &maxErr):
			http.Error(w, "upload exceeds maximum size", http.StatusRequestEntityTooLarge)
		default:
			http.Error(w, "upload failed", http.StatusInternalServerError)
		}
		return
	}
	w.WriteHeader(http.StatusOK)
}

func (s *Local) Stat(_ context.Context, key string) (ObjectInfo, error) {
	path, err := s.safePath(key)
	if err != nil {
		return ObjectInfo{}, err
	}
	stat, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return ObjectInfo{}, ErrObjectNotFound
	}
	if err != nil {
		return ObjectInfo{}, fmt.Errorf("stat local media: %w", err)
	}
	info := ObjectInfo{Size: stat.Size(), ContentType: "application/octet-stream"}
	if metaPath, err := s.metaPath(key); err == nil {
		if raw, readErr := os.ReadFile(metaPath); readErr == nil {
			var meta localMeta
			if json.Unmarshal(raw, &meta) == nil && meta.ContentType != "" {
				info.ContentType = meta.ContentType
			}
		}
	}
	return info, nil
}

func (s *Local) Open(_ context.Context, key string) (io.ReadCloser, error) {
	path, err := s.safePath(key)
	if err != nil {
		return nil, err
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrObjectNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("open local media: %w", err)
	}
	return file, nil
}

func (s *Local) Put(_ context.Context, key string, reader io.Reader, size int64, contentType string) error {
	path, err := s.safePath(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(s.root, 0o750); err != nil {
		return fmt.Errorf("create media root: %w", err)
	}
	if err := os.MkdirAll(filepath.Join(s.root, ".meta"), 0o750); err != nil {
		return fmt.Errorf("create media metadata root: %w", err)
	}
	if _, err := os.Stat(path); err == nil {
		return ErrObjectExists
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("check local media: %w", err)
	}
	tmp, err := os.CreateTemp(s.root, ".upload-*")
	if err != nil {
		return fmt.Errorf("create temporary media: %w", err)
	}
	tmpPath := tmp.Name()
	defer func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}()
	limit := int64(-1)
	if size >= 0 {
		limit = size
	}
	var source io.Reader = reader
	if limit >= 0 {
		source = io.LimitReader(reader, limit+1)
	}
	written, copyErr := io.Copy(tmp, source)
	if copyErr != nil {
		return fmt.Errorf("write local media: %w", copyErr)
	}
	if written == 0 {
		return ErrInvalidUpload
	}
	if limit >= 0 && written > limit {
		return ErrInvalidUpload
	}
	if size >= 0 && written != size {
		return ErrInvalidUpload
	}
	if contentType == "" {
		contentType = "application/octet-stream"
	}
	metaRaw, err := json.Marshal(localMeta{ContentType: contentType, Size: written})
	if err != nil {
		return fmt.Errorf("encode media metadata: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close temporary media: %w", err)
	}
	if err := os.Link(tmpPath, path); err != nil {
		if errors.Is(err, os.ErrExist) {
			return ErrObjectExists
		}
		return fmt.Errorf("publish local media: %w", err)
	}
	metaPath, _ := s.metaPath(key)
	if err := os.WriteFile(metaPath, metaRaw, 0o640); err != nil {
		_ = os.Remove(path)
		return fmt.Errorf("write media metadata: %w", err)
	}
	return nil
}

func (s *Local) Delete(_ context.Context, key string) error {
	path, err := s.safePath(key)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("delete local media: %w", err)
	}
	if metaPath, err := s.metaPath(key); err == nil {
		if err := os.Remove(metaPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("delete local media metadata: %w", err)
		}
	}
	return nil
}
