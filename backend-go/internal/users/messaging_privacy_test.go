package users

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDecodeProfileUpdateMessagingPrivacy(t *testing.T) {
	for _, value := range []string{"ANYONE", "FOLLOWERS", "UNIVERSITY"} {
		t.Run(value, func(t *testing.T) {
			req := httptest.NewRequest("PATCH", "/users/me", strings.NewReader(`{"messagingPrivacy":"`+value+`"}`))
			req.Header.Set("Content-Type", "application/json")
			update, err := DecodeProfileUpdate(req)
			if err != nil {
				t.Fatalf("DecodeProfileUpdate: %v", err)
			}
			if !update.MessagingPrivacy.Present || update.MessagingPrivacy.Text != value {
				t.Fatalf("decoded privacy = %#v; want %s", update.MessagingPrivacy, value)
			}
		})
	}
	req := httptest.NewRequest("PATCH", "/users/me", strings.NewReader(`{"messagingPrivacy":" followers "}`))
	req.Header.Set("Content-Type", "application/json")
	update, err := DecodeProfileUpdate(req)
	if err != nil || update.MessagingPrivacy.Text != "FOLLOWERS" {
		t.Fatalf("normalized messaging privacy = %#v, %v", update.MessagingPrivacy, err)
	}
	for _, body := range []string{`{"messagingPrivacy":"PRIVATE"}`, `{"messagingPrivacy":null}`} {
		req := httptest.NewRequest("PATCH", "/users/me", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if _, err := DecodeProfileUpdate(req); err == nil {
			t.Fatalf("DecodeProfileUpdate(%s) unexpectedly succeeded", body)
		}
	}
}
