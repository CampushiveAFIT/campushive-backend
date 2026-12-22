package media

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"campus-hive/backend-go/internal/config"
)

type fakeS3Object struct {
	data        []byte
	contentType string
}

type fakeS3 struct {
	mu      sync.Mutex
	objects map[string]fakeS3Object
}

func newFakeS3(t *testing.T, bucket string) (*fakeS3, *httptest.Server) {
	t.Helper()
	fake := &fakeS3{objects: map[string]fakeS3Object{}}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		trimmed := strings.TrimPrefix(r.URL.Path, "/")
		parts := strings.SplitN(trimmed, "/", 2)
		if len(parts) == 0 || parts[0] == "" {
			http.Error(w, "missing bucket", http.StatusBadRequest)
			return
		}
		if parts[0] != bucket {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `<Error><Code>NoSuchBucket</Code><Message>missing bucket</Message></Error>`)
			return
		}
		if len(parts) == 1 || parts[1] == "" {
			if r.Method == http.MethodGet && r.URL.Query().Has("location") {
				w.Header().Set("Content-Type", "application/xml")
				_, _ = io.WriteString(w, `<LocationConstraint xmlns="http://s3.amazonaws.com/doc/2006-03-01/">us-east-1</LocationConstraint>`)
				return
			}
			http.Error(w, "missing key", http.StatusBadRequest)
			return
		}
		key := parts[1]
		fake.mu.Lock()
		defer fake.mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			if r.Header.Get("If-None-Match") == "*" {
				if _, exists := fake.objects[key]; exists {
					w.WriteHeader(http.StatusPreconditionFailed)
					return
				}
			}
			body, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, "read body", http.StatusBadRequest)
				return
			}
			contentType := r.Header.Get("Content-Type")
			if contentType == "" {
				contentType = "application/octet-stream"
			}
			fake.objects[key] = fakeS3Object{data: body, contentType: contentType}
			w.Header().Set("ETag", `"test-etag"`)
			w.WriteHeader(http.StatusOK)
		case http.MethodHead:
			object, ok := fake.objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(object.data)))
			w.Header().Set("Content-Type", object.contentType)
			w.Header().Set("ETag", `"test-etag"`)
			w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			object, ok := fake.objects[key]
			if !ok {
				w.Header().Set("Content-Type", "application/xml")
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `<Error><Code>NoSuchKey</Code><Message>missing key</Message></Error>`)
				return
			}
			w.Header().Set("Content-Length", fmt.Sprintf("%d", len(object.data)))
			w.Header().Set("Content-Type", object.contentType)
			w.Header().Set("ETag", `"test-etag"`)
			w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(object.data)
		case http.MethodDelete:
			delete(fake.objects, key)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.Error(w, "unsupported", http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(server.Close)
	return fake, server
}

func TestS3AdapterPresignStatOpenPutDelete(t *testing.T) {
	fake, server := newFakeS3(t, "campus-media")
	storage, err := NewS3(config.S3Cfg{
		Endpoint:       server.URL,
		Region:         "us-east-1",
		Bucket:         "campus-media",
		AccessKey:      "test-access",
		SecretKey:      "test-secret",
		ForcePathStyle: true,
	})
	if err != nil {
		t.Fatalf("NewS3: %v", err)
	}
	ctx := context.Background()
	key := "abcdefghijklmnopqrstuvwx12345678"
	payload := []byte("signed image bytes")
	grant, err := storage.PresignPut(ctx, PresignPutRequest{
		Key:         key,
		ContentType: ContentTypePNG,
		MaxBytes:    int64(len(payload)),
		ExpiresAt:   time.Now().Add(time.Minute),
		BaseURL:     "https://media.test",
	})
	if err != nil {
		t.Fatalf("PresignPut: %v", err)
	}
	if grant.Method != http.MethodPut || !strings.Contains(grant.URL, "X-Amz-Signature=") {
		t.Fatalf("grant = %+v", grant)
	}
	parsedGrant, err := url.Parse(grant.URL)
	if err != nil {
		t.Fatalf("parse presigned URL: %v", err)
	}
	if !strings.Contains(parsedGrant.Query().Get("X-Amz-SignedHeaders"), "content-length") {
		t.Fatalf("presigned headers do not bind the content length: %s", parsedGrant.Query().Get("X-Amz-SignedHeaders"))
	}
	if !strings.Contains(parsedGrant.Query().Get("X-Amz-SignedHeaders"), "if-none-match") {
		t.Fatalf("presigned headers do not prevent overwrites: %s", parsedGrant.Query().Get("X-Amz-SignedHeaders"))
	}
	request, err := http.NewRequest(http.MethodPut, grant.URL, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("new PUT request: %v", err)
	}
	for name, value := range grant.Headers {
		request.Header.Set(name, value)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("PUT presigned URL: %v", err)
	}
	_, _ = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("presigned PUT status = %d", response.StatusCode)
	}
	replay, err := http.NewRequest(http.MethodPut, grant.URL, bytes.NewReader(payload))
	if err != nil {
		t.Fatalf("new replay PUT request: %v", err)
	}
	for name, value := range grant.Headers {
		replay.Header.Set(name, value)
	}
	replayResponse, err := http.DefaultClient.Do(replay)
	if err != nil {
		t.Fatalf("replay presigned PUT: %v", err)
	}
	_ = replayResponse.Body.Close()
	if replayResponse.StatusCode != http.StatusPreconditionFailed {
		t.Fatalf("replay PUT status = %d, want 412", replayResponse.StatusCode)
	}

	stat, err := storage.Stat(ctx, key)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if stat.Size != int64(len(payload)) || stat.ContentType != ContentTypePNG {
		t.Fatalf("stat = %+v", stat)
	}
	reader, err := storage.Open(ctx, key)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	opened, err := io.ReadAll(reader)
	_ = reader.Close()
	if err != nil || !bytes.Equal(opened, payload) {
		t.Fatalf("opened = %q err=%v", opened, err)
	}

	secondKey := "zyxwvutsrqponmlkjihgfedcba987654"
	if err := storage.Put(ctx, secondKey, bytes.NewReader(payload), int64(len(payload)), ContentTypeJPEG); err != nil {
		t.Fatalf("Put: %v", err)
	}
	if stat, err := storage.Stat(ctx, secondKey); err != nil || stat.ContentType != ContentTypeJPEG {
		t.Fatalf("stat second = %+v err=%v", stat, err)
	}
	if err := storage.Delete(ctx, key); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := storage.Stat(ctx, key); !errors.Is(err, ErrObjectNotFound) {
		t.Fatalf("Stat after delete err = %v, want ErrObjectNotFound", err)
	}
	if _, err := storage.Open(ctx, key); !errors.Is(err, ErrObjectNotFound) {
		t.Fatalf("Open after delete err = %v, want ErrObjectNotFound", err)
	}
	if len(fake.objects) != 1 {
		t.Fatalf("fake object count = %d, want 1", len(fake.objects))
	}
}

func TestS3RejectsHTTPWhenTLSIsRequired(t *testing.T) {
	_, server := newFakeS3(t, "campus-media")
	_, err := NewS3(config.S3Cfg{
		Endpoint:       server.URL,
		Bucket:         "campus-media",
		AccessKey:      "test-access",
		SecretKey:      "test-secret",
		ForcePathStyle: true,
		RequireTLS:     true,
	})
	if err == nil {
		t.Fatal("NewS3 accepted an HTTP endpoint when TLS is required")
	}
}
