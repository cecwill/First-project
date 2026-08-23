package paystack

import (
	"crypto/hmac"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
)

// WebhookSignatureHeader is the header Paystack sends the HMAC-SHA512
// signature of the raw request body in, computed with the merchant's
// secret key - their documented webhook-authenticity mechanism (same
// algorithm as Monnify's own, different header name).
const WebhookSignatureHeader = "x-paystack-signature"

// VerifyWebhookSignature - same shape and same caveats as
// monnify.VerifyWebhookSignature: must run over the exact raw bytes
// Paystack sent, before any JSON decoding.
func VerifyWebhookSignature(rawBody []byte, signature, secretKey string) bool {
	if signature == "" {
		return false
	}
	mac := hmac.New(sha512.New, []byte(secretKey))
	mac.Write(rawBody)
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(signature))
}

// WebhookPayload - the events this integration cares about are
// charge.success events with Data.Authorization.Channel ==
// "dedicated_nuban" (a deposit into a Dedicated Virtual Account, as
// opposed to a card charge or other channel this integration never
// initiates) - confirmed via Paystack's published docs: the channel
// indicator for a DVA-funded charge lives in the nested `authorization`
// object, not top-level `data.channel` (some third-party examples show a
// top-level channel field too, which may be specific to card charges -
// authorization.channel is the one Paystack's own dedicated-NUBAN
// documentation shows for this case).
//
// FLAG (genuinely unverified, unlike the channel location above): whether
// Customer.Metadata's arbitrary keys (beyond Paystack's documented
// `custom_fields` array convention for their dashboard) actually round-trip
// through customer creation into every later transaction/webhook
// response the way this integration assumes (see adapter.go's
// CreateVirtualAccount). Verify with a real sandbox customer + deposit
// before relying on this - if account_reference ever comes back empty,
// this is the first thing to check.
type WebhookPayload struct {
	Event string `json:"event"`
	Data  struct {
		Reference     string `json:"reference"`
		Status        string `json:"status"`
		AmountKobo    int64  `json:"amount"`
		Authorization struct {
			Channel string `json:"channel"`
		} `json:"authorization"`
		Customer struct {
			CustomerCode string            `json:"customer_code"`
			Metadata     map[string]string `json:"metadata"`
		} `json:"customer"`
	} `json:"data"`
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
