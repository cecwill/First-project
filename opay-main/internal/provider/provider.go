// Package provider defines the interface every payment processor this
// platform integrates with (Monnify, Paystack, ...) implements -
// VirtualAccountService, WebhookService, and ReconciliationService all
// depend on Provider, never a concrete client, so adding a new payment
// processor only ever means writing a new adapter, never touching
// business logic. This is also the actual mechanism behind not exposing
// which processor is in use to anything outside this service: every
// caller-facing response (see internal/handler) only ever carries
// provider-neutral fields - Name() exists purely for internal storage
// (transactions.payment_provider, virtual_accounts.provider) and
// reconciliation/support, never returned from an API.
package provider

import (
	"context"
	"time"
)

type PaymentStatus string

const (
	StatusPaid    PaymentStatus = "PAID"
	StatusPending PaymentStatus = "PENDING"
	StatusFailed  PaymentStatus = "FAILED"
)

// CreateVirtualAccountParams is provider-neutral input for provisioning a
// dedicated/reserved bank account a customer can deposit into.
type CreateVirtualAccountParams struct {
	UserID           string
	AccountReference string
	AccountName      string
	CustomerEmail    string
	CustomerName     string
}

// VirtualAccount is the provider-neutral result of provisioning one - a
// real bank account number/name/bank the depositor transfers to.
// ProviderRef is that provider's own internal identifier for the account
// (Monnify's reservationReference, Paystack's dedicated-account ID, ...),
// stored for future lookups against that same provider - never exposed
// to callers, purely internal bookkeeping.
type VirtualAccount struct {
	AccountNumber string
	AccountName   string
	BankName      string
	BankCode      string
	ProviderRef   string
}

// PaymentEvent is the provider-neutral shape both a parsed webhook and a
// reconciliation search result reduce to - the one thing WebhookService.
// CreditDeposit needs, regardless of which provider or which path
// (webhook vs. sweep) produced it. AccountReference is the
// CreateVirtualAccountParams.AccountReference this payment funded (see
// VirtualAccountRepository.GetByUserID's own doc comment for why that's
// currently always this platform's own user ID).
//
// CustomerEmail is a fallback identifier, set only when a provider's
// search/sweep response has no way to carry AccountReference back (see
// monnify.Adapter.SearchPaidTransactions's own comment - a real Monnify
// /transactions/search response has no product/reference field at all,
// only the paying customer's email). Left empty for a provider that
// already resolves AccountReference itself (Paystack, and every
// provider's real-time webhook path). ReconciliationService is the only
// caller that ever looks at this field - it resolves email back to a
// user ID via a user lookup before ever calling CreditDeposit, so
// AccountReference stays the single meaning ("this platform's own user
// ID") everywhere else in the system.
type PaymentEvent struct {
	PaymentReference string
	AccountReference string
	CustomerEmail    string
	Amount           float64
	Status           PaymentStatus
}

// Provider is implemented once per payment processor. See the package
// doc comment for why every service in this repo depends on this
// interface instead of a concrete client.
type Provider interface {
	// Name identifies this provider for storage/logging only (e.g.
	// "monnify", "paystack") - never surfaced in any API response.
	Name() string

	CreateVirtualAccount(ctx context.Context, params CreateVirtualAccountParams) (*VirtualAccount, error)

	// VerifyTransaction re-checks a single payment reference against this
	// provider's own authoritative API - used as a defense-in-depth check
	// after a webhook's signature already verified, and directly by
	// reconciliation's per-transaction confirmation where applicable.
	VerifyTransaction(ctx context.Context, paymentReference string) (*PaymentEvent, error)

	// SearchPaidTransactions lists this provider's own PAID transactions
	// in [from, to] - used by ReconciliationService to catch a webhook
	// that never arrived. See each provider's own adapter for how
	// confident that provider's request/response contract is.
	SearchPaidTransactions(ctx context.Context, from, to time.Time) ([]PaymentEvent, error)

	// SignatureHeader is the HTTP header this provider's webhook delivery
	// carries its signature in (e.g. "monnify-signature",
	// "x-paystack-signature") - read by the generic webhook handler
	// before calling VerifyWebhookSignature.
	SignatureHeader() string

	// VerifyWebhookSignature reports whether signature (as read from
	// SignatureHeader()) is valid for body - must run over the exact raw
	// bytes received, before any JSON decoding.
	VerifyWebhookSignature(body []byte, signature string) bool

	// ParseWebhookEvent decodes a webhook body already confirmed
	// authentic into a PaymentEvent. Returns (nil, nil) - not an error -
	// for a well-formed webhook this provider sends for something other
	// than a successful payment (e.g. a pending/failed event, or an
	// event type this integration doesn't act on): the caller should
	// treat that as "nothing to do," not a processing failure.
	ParseWebhookEvent(body []byte) (*PaymentEvent, error)
}
