package media

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	signedURLExpiryParam    = "expires"
	signedURLSignatureParam = "signature"
)

func SignedURL(baseURL, key, secret string, expiresAt time.Time) string {
	if ValidateStorageKey(key) != nil || secret == "" {
		return ""
	}
	expires := strconv.FormatInt(expiresAt.Unix(), 10)
	signature := signStorageKey(key, expires, secret)
	return strings.TrimRight(baseURL, "/") + "/" + url.PathEscape(key) +
		"?" + signedURLExpiryParam + "=" + url.QueryEscape(expires) +
		"&" + signedURLSignatureParam + "=" + url.QueryEscape(signature)
}

func VerifySignedURL(key, expires, signature, secret string, now time.Time) bool {
	if ValidateStorageKey(key) != nil || secret == "" || signature == "" {
		return false
	}
	expiryUnix, err := strconv.ParseInt(expires, 10, 64)
	if err != nil {
		return false
	}
	expiresAt := time.Unix(expiryUnix, 0)
	if !expiresAt.After(now) || expiresAt.After(now.Add(SignedURLTTL+time.Minute)) {
		return false
	}
	expected, err := hex.DecodeString(signStorageKey(key, expires, secret))
	if err != nil {
		return false
	}
	actual, err := hex.DecodeString(signature)
	return err == nil && hmac.Equal(actual, expected)
}

func signStorageKey(key, expires, secret string) string {
	mac := hmac.New(sha256.New, []byte(secret))
	_, _ = mac.Write([]byte(key + "\n" + expires))
	return hex.EncodeToString(mac.Sum(nil))
}
