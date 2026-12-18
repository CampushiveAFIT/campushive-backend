package media

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"campus-hive/backend-go/internal/config"

	"github.com/go-chi/chi/v5"
)

func TestLocalSignedUploadEnforcesSignatureTypeAndSize(t *testing.T) {
	local := NewLocal(t.TempDir(), "test-signing-secret")
	router := chi.NewRouter()
	router.Put("/api/v1/media-storage/{key}", local.HandleUpload)
	key := "abcdefghijklmnopqrstuvwx12345678"
	grant, err := local.PresignPut(context.Background(), PresignPutRequest{
		Key:         key,
		ContentType: "image/png",
		MaxBytes:    4,
		ExpiresAt:   time.Now().Add(time.Minute),
		BaseURL:     "http://media.test/api/v1",
	})
	if err != nil {
		t.Fatalf("PresignPut: %v", err)
	}
	parsed, err := url.Parse(grant.URL)
	if err != nil {
		t.Fatalf("parse grant URL: %v", err)
	}
	perform := func(method, target, contentType string, body []byte) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, target, bytes.NewReader(body))
		if contentType != "" {
			request.Header.Set("Content-Type", contentType)
		}
		recorder := httptest.NewRecorder()
		router.ServeHTTP(recorder, request)
		return recorder
	}

	oversize := perform(http.MethodPut, parsed.String(), "image/png", []byte("12345"))
	if oversize.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize status = %d, body = %s", oversize.Code, oversize.Body.String())
	}
	wrongType := perform(http.MethodPut, parsed.String(), "image/jpeg", []byte("1234"))
	if wrongType.Code != http.StatusBadRequest {
		t.Fatalf("wrong content type status = %d, want 400", wrongType.Code)
	}
	tamperedQuery := parsed.Query()
	tamperedQuery.Set("maxBytes", "100000")
	tamperedURL := *parsed
	tamperedURL.RawQuery = tamperedQuery.Encode()
	tampered := perform(http.MethodPut, tamperedURL.String(), "image/png", []byte("1234"))
	if tampered.Code != http.StatusForbidden {
		t.Fatalf("tampered signature status = %d, want 403", tampered.Code)
	}

	valid := perform(http.MethodPut, parsed.String(), "image/png", []byte("1234"))
	if valid.Code != http.StatusOK {
		t.Fatalf("valid upload status = %d, body = %s", valid.Code, valid.Body.String())
	}
	info, err := local.Stat(context.Background(), key)
	if err != nil {
		t.Fatalf("Stat: %v", err)
	}
	if info.Size != 4 || info.ContentType != "image/png" {
		t.Fatalf("stored info = %+v", info)
	}
	again := perform(http.MethodPut, parsed.String(), "image/png", []byte("1234"))
	if again.Code != http.StatusConflict {
		t.Fatalf("duplicate upload status = %d, want 409", again.Code)
	}

	expiredGrant, err := local.PresignPut(context.Background(), PresignPutRequest{
		Key:         "zyxwvutsrqponmlkjihgfedcba987654",
		ContentType: "image/png",
		MaxBytes:    4,
		ExpiresAt:   time.Now().Add(-time.Minute),
		BaseURL:     "http://media.test/api/v1",
	})
	if err != nil {
		t.Fatalf("expired PresignPut: %v", err)
	}
	expiredURL, _ := url.Parse(expiredGrant.URL)
	expired := perform(http.MethodPut, expiredURL.String(), "image/png", []byte("1234"))
	if expired.Code != http.StatusForbidden {
		t.Fatalf("expired grant status = %d, want 403", expired.Code)
	}
	if _, err := local.Stat(context.Background(), "zyxwvutsrqponmlkjihgfedcba987654"); !errors.Is(err, ErrObjectNotFound) {
		t.Fatalf("expired upload should not exist, err = %v", err)
	}
}

func testImage(width, height int) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 3), G: uint8(y * 5), B: 120, A: 255})
		}
	}
	return img
}

func pngBytes(t *testing.T, width, height int) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, testImage(width, height)); err != nil {
		t.Fatalf("encode PNG: %v", err)
	}
	return out.Bytes()
}

func jpegBytes(t *testing.T, width, height int) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := jpeg.Encode(&out, testImage(width, height), &jpeg.Options{Quality: 90}); err != nil {
		t.Fatalf("encode JPEG: %v", err)
	}
	return out.Bytes()
}

func testMediaConfig() config.MediaCfg {
	return NormalizeSettings(config.MediaCfg{
		MaxAvatarBytes: 5 * 1024 * 1024,
		MaxImageBytes:  10 * 1024 * 1024,
		MaxVideoBytes:  20 * 1024 * 1024,
		MaxPixels:      1_000_000,
		MaxDimension:   2000,
	})
}

func TestInspectImageRejectsBadSignaturesBombsAndAnimation(t *testing.T) {
	cfg := testMediaConfig()
	valid := pngBytes(t, 20, 20)
	info, err := inspectImage(valid, cfg)
	if err != nil || info.Width != 20 || info.Height != 20 || info.ContentType != ContentTypePNG {
		t.Fatalf("valid image info=%+v err=%v", info, err)
	}
	if _, err := inspectImage([]byte("not an image at all"), cfg); err == nil {
		t.Fatal("expected bad signature to be rejected")
	}
	if detectImageMagic(jpegBytes(t, 4, 4)) != ContentTypeJPEG {
		t.Fatal("JPEG signature was not detected")
	}
	bombCfg := cfg
	bombCfg.MaxPixels = 100
	if _, err := inspectImage(valid, bombCfg); err == nil {
		t.Fatal("expected pixel bomb to be rejected")
	}
	bombCfg = cfg
	bombCfg.MaxDimension = 10
	if _, err := inspectImage(valid, bombCfg); err == nil {
		t.Fatal("expected oversized dimensions to be rejected")
	}
	apng := append([]byte{}, valid[:8]...)
	apng = append(apng, 0, 0, 0, 0, 'a', 'c', 'T', 'L', 0, 0, 0, 0)
	if _, err := inspectImage(apng, cfg); err == nil || !strings.Contains(err.Error(), "animated") {
		t.Fatalf("expected animated PNG rejection, err=%v", err)
	}
}

func TestProcessImageBoundsStripsMetadata(t *testing.T) {
	cfg := testMediaConfig()
	base := jpegBytes(t, 800, 400)
	exif := []byte{0xff, 0xe1, 0x00, 0x14, 'E', 'x', 'i', 'f', 0, 0, 'G', 'P', 'S', 0, 0, 0, 0, 0, 0, 0, 0, 0}
	withExif := append(append([]byte{}, base[:2]...), append(exif, base[2:]...)...)
	processed, err := processImage(withExif, PurposeAvatar, cfg)
	if err != nil {
		t.Fatalf("processImage: %v", err)
	}
	if processed.Width != 512 || processed.Height != 256 {
		t.Fatalf("processed size = %dx%d, want 512x256", processed.Width, processed.Height)
	}
	if bytes.Contains(processed.Output, []byte("Exif")) || bytes.Contains(processed.Output, []byte("GPS")) {
		t.Fatal("metadata was not stripped from output")
	}
	mainImage, err := jpeg.Decode(bytes.NewReader(processed.Output))
	if err != nil {
		t.Fatalf("decode output: %v", err)
	}
	thumbImage, err := jpeg.Decode(bytes.NewReader(processed.Thumbnail))
	if err != nil {
		t.Fatalf("decode thumbnail: %v", err)
	}
	if mainImage.Bounds().Dx() > 512 || mainImage.Bounds().Dy() > 512 {
		t.Fatalf("main image bounds = %v", mainImage.Bounds())
	}
	if thumbImage.Bounds().Dx() != 128 || thumbImage.Bounds().Dy() != 128 {
		t.Fatalf("thumbnail bounds = %v, want 128x128", thumbImage.Bounds())
	}
}

func box(typ string, payload []byte) []byte {
	out := make([]byte, 8+len(payload))
	size := uint32(8 + len(payload))
	out[0] = byte(size >> 24)
	out[1] = byte(size >> 16)
	out[2] = byte(size >> 8)
	out[3] = byte(size)
	copy(out[4:8], typ)
	copy(out[8:], payload)
	return out
}

func TestMP4MetadataParserReadsDimensionsAndDuration(t *testing.T) {
	mvhd := make([]byte, 100)
	mvhd[0] = 0
	mvhd[12] = 0
	mvhd[13] = 0
	mvhd[14] = 0x03
	mvhd[15] = 0xe8
	mvhd[16] = 0
	mvhd[17] = 0
	mvhd[18] = 0x09
	mvhd[19] = 0xc4
	tkhd := make([]byte, 24)
	tkhd[16] = 0x02
	tkhd[17] = 0x80
	tkhd[20] = 0x01
	tkhd[21] = 0x68
	moov := append(box("mvhd", mvhd), box("trak", box("tkhd", tkhd))...)
	mp4 := append(box("ftyp", []byte("isom\x00\x00\x02\x00isom")), box("moov", moov)...)
	width, height, duration, ok := inspectMP4Metadata(bytes.NewReader(mp4))
	if !ok || width != 640 || height != 360 || duration != 2500 {
		t.Fatalf("metadata = %dx%d %dms ok=%v, want 640x360 2500ms", width, height, duration, ok)
	}
	if inspectVideoSignature(mp4, ContentTypeMP4) != nil {
		t.Fatal("valid MP4 signature rejected")
	}
	if inspectVideoSignature([]byte("not a video file"), ContentTypeMP4) == nil {
		t.Fatal("invalid MP4 signature accepted")
	}
}
