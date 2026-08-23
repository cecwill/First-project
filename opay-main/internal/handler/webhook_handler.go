package handler

import (
	"context"
	"io"
	"log"
	"net/http"

	"github.com/JpEbuka/opay/internal/provider"
	"github.com/JpEbuka/opay/internal/utils"
)

// webhookCrediter is the one method WebhookHandler needs from
// WebhookService - narrowed so tests can fake it without a real DB.
type webhookCrediter interface {
	CreditDeposit(ctx context.Context, paymentReference, accountReference, providerName string, amount float64) error
}

// WebhookHandler is generic across payment providers - one instance per
// registered provider.Provider (see cmd/main.go, one route each: every
// provider signs and shapes its webhooks differently). Once past
// signature verification and payload parsing - both delegated to
// provider, the only thing here allowed to know that provider's specific
// header/algorithm/payload shape - everything else is identical
// regardless of which provider this instance is bound to.
type WebhookHandler struct {
	service  webhookCrediter
	provider provider.Provider
}

func NewWebhookHandler(service webhookCrediter, prov provider.Provider) *WebhookHandler {
	return &WebhookHandler{service: service, provider: prov}
}

func (h *WebhookHandler) HandleWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		utils.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	// Verify authenticity over the exact raw bytes before doing anything
	// else - must happen before JSON decoding (decode-then-re-marshal
	// wouldn't reproduce the same bytes the provider signed). See each
	// provider's own VerifyWebhookSignature doc comment for its header/
	// algorithm and "verify against a real delivery" caveat.
	signature := r.Header.Get(h.provider.SignatureHeader())
	if !h.provider.VerifyWebhookSignature(body, signature) {
		utils.Error(w, "invalid signature", http.StatusUnauthorized)
		return
	}

	event, err := h.provider.ParseWebhookEvent(body)
	if err != nil {
		utils.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if event == nil || event.Status != provider.StatusPaid {
		// A well-formed webhook this integration doesn't act on (wrong
		// event type, not yet PAID, ...) - not an error, nothing to do.
		utils.Success(w, http.StatusOK, "Webhook received", nil)
		return
	}

	// Re-verify against the provider's own authoritative API - defense
	// against a payload that passed signature verification but doesn't
	// reflect that provider's actual current transaction state (e.g. a
	// stale/replayed-but-validly-signed delivery).
	confirmed, err := h.provider.VerifyTransaction(r.Context(), event.PaymentReference)
	if err != nil {
		log.Printf("webhook (%s): verify transaction: %v", h.provider.Name(), err)
		utils.Error(w, "webhook processing failed", http.StatusInternalServerError)
		return
	}
	if confirmed.Status != provider.StatusPaid {
		utils.Success(w, http.StatusOK, "Webhook received", nil)
		return
	}

	if err := h.service.CreditDeposit(r.Context(), event.PaymentReference, event.AccountReference, h.provider.Name(), event.Amount); err != nil {
		// Every error here is this service's own infrastructure/logic
		// failure (DB errors) - a 500, not e.g. a 400, so the provider's
		// own webhook retry policy kicks in rather than treating this as
		// a permanent rejection. Real error detail goes to the server log
		// only - this endpoint has no caller who should see internal
		// detail, unlike api-gateway's client-facing surface.
		log.Printf("webhook (%s): %v", h.provider.Name(), err)
		utils.Error(w, "webhook processing failed", http.StatusInternalServerError)
		return
	}

	utils.Success(w, http.StatusOK, "Webhook processed successfully", nil)
}
