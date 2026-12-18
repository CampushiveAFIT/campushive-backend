package media

import (
	"bytes"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/jpeg"
	_ "image/png"
	"io"
	"math"
	"strings"
	"time"

	"campus-hive/backend-go/internal/config"

	"golang.org/x/image/draw"
	_ "golang.org/x/image/webp"
)

const (
	PurposeAvatar            = "AVATAR"
	PurposePostImage         = "POST_IMAGE"
	PurposePostVideo         = "POST_VIDEO"
	SignedURLTTL             = 5 * time.Minute
	DevelopmentSigningSecret = "campus-hive-media-development-secret"
)

const (
	ContentTypeJPEG = "image/jpeg"
	ContentTypePNG  = "image/png"
	ContentTypeWebP = "image/webp"
	ContentTypeMP4  = "video/mp4"
	ContentTypeWebM = "video/webm"
	ContentTypeMOV  = "video/quicktime"
)

func NormalizeSettings(cfg config.MediaCfg) config.MediaCfg {
	if cfg.Driver == "" {
		cfg.Driver = config.DefaultMediaDriver
	}
	if cfg.LocalDir == "" {
		cfg.LocalDir = config.DefaultMediaLocalDir
	}
	if cfg.SigningSecret == "" {
		cfg.SigningSecret = DevelopmentSigningSecret
	}
	if cfg.UploadTTLSec <= 0 {
		cfg.UploadTTLSec = config.DefaultMediaUploadTTLSec
	}
	if cfg.MaxAvatarBytes <= 0 {
		cfg.MaxAvatarBytes = config.DefaultMediaMaxAvatarBytes
	}
	if cfg.MaxImageBytes <= 0 {
		cfg.MaxImageBytes = config.DefaultMediaMaxImageBytes
	}
	if cfg.MaxVideoBytes <= 0 {
		cfg.MaxVideoBytes = config.DefaultMediaMaxVideoBytes
	}
	if cfg.MaxPixels <= 0 {
		cfg.MaxPixels = config.DefaultMediaMaxPixels
	}
	if cfg.MaxDimension <= 0 {
		cfg.MaxDimension = config.DefaultMediaMaxDimension
	}
	if cfg.CleanupRetentionSec < 0 {
		cfg.CleanupRetentionSec = config.DefaultMediaCleanupRetentionSec
	}
	if cfg.SweepIntervalSec <= 0 {
		cfg.SweepIntervalSec = config.DefaultMediaSweepIntervalSec
	}
	return cfg
}

func NormalizePurpose(raw string) (string, error) {
	purpose := strings.ToUpper(strings.TrimSpace(raw))
	switch purpose {
	case PurposeAvatar, PurposePostImage, PurposePostVideo:
		return purpose, nil
	default:
		return "", fmt.Errorf("purpose must be AVATAR, POST_IMAGE, or POST_VIDEO")
	}
}

func normalizeContentType(raw string) string {
	base := strings.ToLower(strings.TrimSpace(strings.Split(raw, ";")[0]))
	switch base {
	case "image/jpg":
		return ContentTypeJPEG
	default:
		return base
	}
}

func validateUploadRequest(purpose, contentType string, size int64, cfg config.MediaCfg) (string, string, int64, error) {
	purpose, err := NormalizePurpose(purpose)
	if err != nil {
		return "", "", 0, err
	}
	contentType = normalizeContentType(contentType)
	allowed := false
	switch purpose {
	case PurposeAvatar:
		allowed = contentType == ContentTypeJPEG || contentType == ContentTypePNG || contentType == ContentTypeWebP
	case PurposePostImage:
		allowed = contentType == ContentTypeJPEG || contentType == ContentTypePNG || contentType == ContentTypeWebP
	case PurposePostVideo:
		allowed = contentType == ContentTypeMP4 || contentType == ContentTypeWebM || contentType == ContentTypeMOV
	}
	if !allowed {
		return "", "", 0, fmt.Errorf("contentType is not supported for %s", purpose)
	}
	maxBytes := cfg.MaxImageBytes
	switch purpose {
	case PurposeAvatar:
		maxBytes = cfg.MaxAvatarBytes
	case PurposePostVideo:
		maxBytes = cfg.MaxVideoBytes
	}
	if size <= 0 {
		return "", "", 0, fmt.Errorf("sizeBytes must be greater than zero")
	}
	if size > maxBytes {
		return "", "", 0, fmt.Errorf("sizeBytes must not exceed %d bytes", maxBytes)
	}
	return purpose, contentType, maxBytes, nil
}

func maxBytesForPurpose(purpose string, cfg config.MediaCfg) int64 {
	switch purpose {
	case PurposeAvatar:
		return cfg.MaxAvatarBytes
	case PurposePostVideo:
		return cfg.MaxVideoBytes
	default:
		return cfg.MaxImageBytes
	}
}

func readLimited(r io.Reader, max int64) ([]byte, error) {
	limited := io.LimitReader(r, max+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > max {
		return nil, errors.New("file exceeds maximum size")
	}
	return data, nil
}

func detectImageMagic(data []byte) string {
	switch {
	case len(data) >= 3 && data[0] == 0xff && data[1] == 0xd8 && data[2] == 0xff:
		return ContentTypeJPEG
	case len(data) >= 8 && bytes.Equal(data[:8], []byte{0x89, 'P', 'N', 'G', 0x0d, 0x0a, 0x1a, 0x0a}):
		return ContentTypePNG
	case len(data) >= 12 && bytes.Equal(data[:4], []byte("RIFF")) && bytes.Equal(data[8:12], []byte("WEBP")):
		return ContentTypeWebP
	default:
		return ""
	}
}

type DecodedImageInfo struct {
	ContentType string
	Width       int
	Height      int
}

func inspectImage(data []byte, cfg config.MediaCfg) (DecodedImageInfo, error) {
	detected := detectImageMagic(data)
	if detected == "" {
		return DecodedImageInfo{}, errors.New("file signature is not a supported image")
	}
	if isAnimatedImage(data, detected) {
		return DecodedImageInfo{}, errors.New("animated images are not supported")
	}
	imageConfig, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return DecodedImageInfo{}, errors.New("image could not be decoded")
	}
	formatContentType := map[string]string{
		"jpeg": ContentTypeJPEG,
		"png":  ContentTypePNG,
		"webp": ContentTypeWebP,
	}
	if formatContentType[format] != detected {
		return DecodedImageInfo{}, errors.New("image signature does not match its content")
	}
	if imageConfig.Width <= 0 || imageConfig.Height <= 0 {
		return DecodedImageInfo{}, errors.New("image dimensions are invalid")
	}
	if imageConfig.Width > cfg.MaxDimension || imageConfig.Height > cfg.MaxDimension {
		return DecodedImageInfo{}, errors.New("image dimensions exceed the configured maximum")
	}
	pixels := int64(imageConfig.Width) * int64(imageConfig.Height)
	if pixels > cfg.MaxPixels {
		return DecodedImageInfo{}, errors.New("image pixel count exceeds the configured maximum")
	}
	return DecodedImageInfo{ContentType: detected, Width: imageConfig.Width, Height: imageConfig.Height}, nil
}

func isAnimatedImage(data []byte, contentType string) bool {
	switch contentType {
	case ContentTypePNG:
		offset := 8
		for offset+12 <= len(data) {
			length := int(uint32(data[offset])<<24 | uint32(data[offset+1])<<16 | uint32(data[offset+2])<<8 | uint32(data[offset+3]))
			chunkType := string(data[offset+4 : offset+8])
			if chunkType == "acTL" {
				return true
			}
			if length < 0 || offset+12+length > len(data) {
				return false
			}
			offset += 12 + length
		}
	case ContentTypeWebP:
		offset := 12
		for offset+8 <= len(data) {
			fourCC := string(data[offset : offset+4])
			if fourCC == "ANIM" || fourCC == "ANMF" {
				return true
			}
			length := int(uint32(data[offset+4]) | uint32(data[offset+5])<<8 | uint32(data[offset+6])<<16 | uint32(data[offset+7])<<24)
			if length < 0 || offset+8+length > len(data) {
				return false
			}
			offset += 8 + length + (length & 1)
		}
	}
	return false
}

func inspectVideoSignature(head []byte, contentType string) error {
	contentType = normalizeContentType(contentType)
	switch contentType {
	case ContentTypeMP4, ContentTypeMOV:
		if len(head) < 12 || !bytes.Equal(head[4:8], []byte("ftyp")) {
			return errors.New("file signature is not a supported MP4/MOV video")
		}
	case ContentTypeWebM:
		if len(head) < 4 || !bytes.Equal(head[:4], []byte{0x1a, 0x45, 0xdf, 0xa3}) {
			return errors.New("file signature is not a supported WebM video")
		}
	default:
		return errors.New("video content type is not supported")
	}
	return nil
}

type ProcessedImage struct {
	Output    []byte
	Thumbnail []byte
	Width     int
	Height    int
}

func processImage(data []byte, purpose string, cfg config.MediaCfg) (ProcessedImage, error) {
	info, err := inspectImage(data, cfg)
	if err != nil {
		return ProcessedImage{}, err
	}
	decoded, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return ProcessedImage{}, errors.New("image could not be decoded")
	}
	bounds := decoded.Bounds()
	if bounds.Dx() != info.Width || bounds.Dy() != info.Height {
		return ProcessedImage{}, errors.New("decoded image dimensions changed unexpectedly")
	}
	maxSide := 2048
	thumbSide := 512
	if purpose == PurposeAvatar {
		maxSide = 512
		thumbSide = 128
	}
	main := resizeFit(decoded, maxSide)
	var thumb *image.RGBA
	if purpose == PurposeAvatar {
		thumb = resizeCoverSquare(decoded, thumbSide)
	} else {
		thumb = resizeFit(decoded, thumbSide)
	}
	mainBytes, err := flattenAndEncodeJPEG(main, 85)
	if err != nil {
		return ProcessedImage{}, fmt.Errorf("encode normalized image: %w", err)
	}
	thumbBytes, err := flattenAndEncodeJPEG(thumb, 80)
	if err != nil {
		return ProcessedImage{}, fmt.Errorf("encode image thumbnail: %w", err)
	}
	return ProcessedImage{
		Output:    mainBytes,
		Thumbnail: thumbBytes,
		Width:     main.Bounds().Dx(),
		Height:    main.Bounds().Dy(),
	}, nil
}

func sizeToFit(width, height, maxSide int) (int, int) {
	if width <= maxSide && height <= maxSide {
		return width, height
	}
	scale := math.Min(float64(maxSide)/float64(width), float64(maxSide)/float64(height))
	w := int(math.Round(float64(width) * scale))
	h := int(math.Round(float64(height) * scale))
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	return w, h
}

func resizeFit(src image.Image, maxSide int) *image.RGBA {
	bounds := src.Bounds()
	w, h := sizeToFit(bounds.Dx(), bounds.Dy(), maxSide)
	dst := image.NewRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, bounds, draw.Over, nil)
	return dst
}

func resizeCoverSquare(src image.Image, side int) *image.RGBA {
	bounds := src.Bounds()
	w := bounds.Dx()
	h := bounds.Dy()
	cropSize := w
	if h < cropSize {
		cropSize = h
	}
	x0 := bounds.Min.X + (w-cropSize)/2
	y0 := bounds.Min.Y + (h-cropSize)/2
	crop := image.Rect(x0, y0, x0+cropSize, y0+cropSize)
	dst := image.NewRGBA(image.Rect(0, 0, side, side))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, crop, draw.Over, nil)
	return dst
}

func flattenAndEncodeJPEG(src image.Image, quality int) ([]byte, error) {
	bg := image.NewRGBA(src.Bounds())
	draw.Draw(bg, bg.Bounds(), image.NewUniform(color.White), image.Point{}, draw.Src)
	draw.Draw(bg, bg.Bounds(), src, src.Bounds().Min, draw.Over)
	var out bytes.Buffer
	if err := jpeg.Encode(&out, bg, &jpeg.Options{Quality: quality}); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}
