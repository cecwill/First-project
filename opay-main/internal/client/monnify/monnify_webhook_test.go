package monnify

import (
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"testing"
)

func sign(body []byte, secretKey string) string {
	mac := hmac.New(sha512.New, []byte(secretKey))
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func TestVerifyWebhookSignature_ValidSignatureMatches(t *testing.T) {
	body := []byte(`{"eventType":"SUCCESSFUL_TRANSACTION"}`)
	secretKey := "test-secret-key"
	signature := sign(body, secretKey)

	if !VerifyWebhookSignature(body, signature, secretKey) {
		t.Error("VerifyWebhookSignature = false, want true for a correctly computed signature")
	}
}

func TestVerifyWebhookSignature_WrongSecretKeyFails(t *testing.T) {
	body := []byte(`{"eventType":"SUCCESSFUL_TRANSACTION"}`)
	signature := sign(body, "the-real-secret-key")

	if VerifyWebhookSignature(body, signature, "an-attackers-guess") {
		t.Error("VerifyWebhookSignature = true, want false for a signature computed with a different key")
	}
}

func TestVerifyWebhookSignature_TamperedBodyFails(t *testing.T) {
	secretKey := "test-secret-key"
	signature := sign([]byte(`{"amount":100}`), secretKey)

	if VerifyWebhookSignature([]byte(`{"amount":100000}`), signature, secretKey) {
		t.Error("VerifyWebhookSignature = true, want false once the body no longer matches what was signed")
	}
}

func TestVerifyWebhookSignature_EmptySignatureFails(t *testing.T) {
	body := []byte(`{"eventType":"SUCCESSFUL_TRANSACTION"}`)
	if VerifyWebhookSignature(body, "", "any-key") {
		t.Error("VerifyWebhookSignature = true, want false for a missing signature header")
	}
}
