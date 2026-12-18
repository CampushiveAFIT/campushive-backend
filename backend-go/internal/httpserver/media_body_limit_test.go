package httpserver

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"campus-hive/backend-go/internal/config"
)

func TestLargeLocalMediaPathBodyLimit(t *testing.T) {
	var received int64
	cfg := config.MediaCfg{MaxVideoBytes: 4 << 20, MaxImageBytes: 2 << 20, MaxAvatarBytes: 1 << 20}
	mediaLimit := maxMediaUploadBytes(cfg)
	if mediaLimit != 4<<20 {
		t.Fatalf("maxMediaUploadBytes = %d, want %d", mediaLimit, 4<<20)
	}
	middleware := mediaAwareBodyLimit(64, mediaLimit)
	handler := middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		received = int64(len(data))
		w.WriteHeader(http.StatusOK)
	}))

	const uploadSize = 2 << 20
	upload := httptest.NewRequest(http.MethodPut, "/api/v1/media-storage/abcdefghijklmnopqrstuvwx12345678", bytes.NewReader(make([]byte, uploadSize)))
	uploadRecorder := httptest.NewRecorder()
	handler.ServeHTTP(uploadRecorder, upload)
	if uploadRecorder.Code != http.StatusOK || received != uploadSize {
		t.Fatalf("media PUT status=%d received=%d, want 200/%d", uploadRecorder.Code, received, uploadSize)
	}

	json := httptest.NewRequest(http.MethodPost, "/api/v1/posts", bytes.NewReader(make([]byte, 65)))
	jsonRecorder := httptest.NewRecorder()
	handler.ServeHTTP(jsonRecorder, json)
	if jsonRecorder.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("JSON POST status = %d, want 413", jsonRecorder.Code)
	}
}
