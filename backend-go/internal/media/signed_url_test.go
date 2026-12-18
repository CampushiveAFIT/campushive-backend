package media

import (
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestSignedURLVerification(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	key := "abcdefghijklmnopqrstuvwx12345678"
	secret := "test-secret"
	signed := SignedURL("https://media.example.test/files", key, secret, now.Add(SignedURLTTL))
	parsed, err := url.Parse(signed)
	if err != nil {
		t.Fatalf("parse signed URL: %v", err)
	}
	query := parsed.Query()
	if !VerifySignedURL(key, query.Get(signedURLExpiryParam), query.Get(signedURLSignatureParam), secret, now) {
		t.Fatal("valid signed URL was rejected")
	}
	if VerifySignedURL(key, query.Get(signedURLExpiryParam), query.Get(signedURLSignatureParam), "wrong-secret", now) {
		t.Fatal("signed URL verified with the wrong secret")
	}
	if VerifySignedURL(key+"x", query.Get(signedURLExpiryParam), query.Get(signedURLSignatureParam), secret, now) {
		t.Fatal("signature verified for a different key")
	}
	if VerifySignedURL(key, query.Get(signedURLExpiryParam), query.Get(signedURLSignatureParam), secret, now.Add(SignedURLTTL+time.Second)) {
		t.Fatal("expired signed URL was accepted")
	}
	farFutureURL := SignedURL("https://media.example.test/files", key, secret, now.Add(2*SignedURLTTL))
	farFutureQuery := mustParseQuery(t, farFutureURL)
	if VerifySignedURL(key, farFutureQuery.Get(signedURLExpiryParam), farFutureQuery.Get(signedURLSignatureParam), secret, now) {
		t.Fatal("overlong signed URL was accepted")
	}
	if !strings.HasPrefix(signed, "https://media.example.test/files/") {
		t.Fatalf("signed URL = %q", signed)
	}
}

func mustParseQuery(t *testing.T, raw string) url.Values {
	t.Helper()
	parsed, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("parse URL %q: %v", raw, err)
	}
	return parsed.Query()
}
