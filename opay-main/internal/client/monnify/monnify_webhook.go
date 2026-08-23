package monnify

import (
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
)

// WebhookSignatureHeader is the header Monnify sends the HMAC-SHA512
// signature of the raw request body in, computed with the merchant's
// client secret key - their documented webhook-authenticity mechanism.
// FLAG: implemented from documentation, not verified against a real
// webhook delivery from this account's own Monnify dashboard yet - confirm
// the header name and algorithm against an actual sandbox delivery before
// relying on this to gate production traffic.
const WebhookSignatureHeader = "monnify-signature"

// VerifyWebhookSignature reports whether signature (as received in the
// WebhookSignatureHeader) matches the HMAC-SHA512 of rawBody computed with
// secretKey - the caller's MONNIFY_SECRET_KEY, the same credential used to
// authenticate outbound calls to Monnify. Must run over the exact raw
// bytes Monnify sent, before any JSON decoding (decoding then
// re-marshaling would not reproduce byte-for-byte the same input the
// signature was computed over - field order, spacing, etc. aren't
// guaranteed to round-trip).
func VerifyWebhookSignature(rawBody []byte, signature, secretKey string) bool {
	if signature == "" {
		return false
	}
	mac := hmac.New(sha512.New, []byte(secretKey))
	mac.Write(rawBody)
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(signature))
}

// DecodeWebhookPayload decodes a webhook body already confirmed authentic
// (see VerifyWebhookSignature) into a WebhookPayload.
func DecodeWebhookPayload(body []byte) (*WebhookPayload, error) {
	var payload WebhookPayload
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, err
	}
	return &payload, nil
}

type WebhookPayload struct {
	EventType string `json:"eventType"`
	EventData struct {
		PaymentReference     string  `json:"paymentReference"`
		TransactionReference string  `json:"transactionReference"`
		Amount               float64 `json:"amount"`
		PaidOn               string  `json:"paidOn"`
		PaymentStatus        string  `json:"paymentStatus"`
		PaymentDescription   string  `json:"paymentDescription"`
		Currency             string  `json:"currency"`
		SettlementAmount     float64 `json:"settlementAmount"`
		Customer             struct {
			Name  string `json:"name"`
			Email string `json:"email"`
		} `json:"customer"`
		Product struct {
			Reference string `json:"reference"`
			Type      string `json:"type"`
		} `json:"product"`
	} `json:"eventData"`
}
