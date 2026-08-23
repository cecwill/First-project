package monnify

import (
	"context"
	"time"

	"github.com/JpEbuka/opay/internal/provider"
)

// Adapter wraps MonnifyClient to satisfy provider.Provider - the only
// thing in this repo that's allowed to know Monnify's own request/
// response shapes and webhook conventions; everything above this adapter
// (VirtualAccountService, WebhookService, ReconciliationService) only
// ever sees the provider-neutral types in package provider.
type Adapter struct {
	client *MonnifyClient
}

func NewAdapter(client *MonnifyClient) *Adapter {
	return &Adapter{client: client}
}

func (a *Adapter) Name() string { return "monnify" }

func (a *Adapter) CreateVirtualAccount(ctx context.Context, params provider.CreateVirtualAccountParams) (*provider.VirtualAccount, error) {
	token, err := a.client.Authenticate(ctx)
	if err != nil {
		return nil, err
	}

	resp, err := a.client.CreateReservedAccount(ctx, token, CreateReservedAccountRequest{
		AccountReference:     params.AccountReference,
		AccountName:          params.AccountName,
		CurrencyCode:         "NGN",
		CustomerEmail:        params.CustomerEmail,
		CustomerName:         params.CustomerName,
		GetAllAvailableBanks: true,
	})
	if err != nil {
		return nil, err
	}

	return &provider.VirtualAccount{
		AccountNumber: resp.ResponseBody.AccountNumber,
		AccountName:   resp.ResponseBody.AccountName,
		BankName:      resp.ResponseBody.BankName,
		BankCode:      resp.ResponseBody.BankCode,
		ProviderRef:   resp.ResponseBody.ReservationReference,
	}, nil
}

func (a *Adapter) VerifyTransaction(ctx context.Context, paymentReference string) (*provider.PaymentEvent, error) {
	token, err := a.client.Authenticate(ctx)
	if err != nil {
		return nil, err
	}

	resp, err := a.client.VerifyTransaction(ctx, token, paymentReference)
	if err != nil {
		return nil, err
	}

	return &provider.PaymentEvent{
		PaymentReference: resp.ResponseBody.PaymentReference,
		AccountReference: resp.ResponseBody.AccountReference,
		Amount:           resp.ResponseBody.AmountPaid,
		Status:           normalizeStatus(resp.ResponseBody.PaymentStatus),
	}, nil
}

func (a *Adapter) SearchPaidTransactions(ctx context.Context, from, to time.Time) ([]provider.PaymentEvent, error) {
	token, err := a.client.Authenticate(ctx)
	if err != nil {
		return nil, err
	}

	txns, err := a.client.SearchTransactions(ctx, token, from, to)
	if err != nil {
		return nil, err
	}

	events := make([]provider.PaymentEvent, 0, len(txns))
	for _, t := range txns {
		events = append(events, provider.PaymentEvent{
			PaymentReference: t.PaymentReference,
			// No AccountReference here - see SearchedTransaction's own
			// comment on why the search response can't carry it.
			// CustomerEmail is what ReconciliationService resolves
			// instead.
			CustomerEmail: t.CustomerDTO.Email,
			Amount:        t.Amount,
			Status:        normalizeStatus(t.PaymentStatus),
		})
	}
	return events, nil
}

func (a *Adapter) SignatureHeader() string { return WebhookSignatureHeader }

func (a *Adapter) VerifyWebhookSignature(body []byte, signature string) bool {
	return VerifyWebhookSignature(body, signature, a.client.secretKey)
}

// ParseWebhookEvent returns (nil, nil) for any webhook this integration
// doesn't act on (see WebhookPayload's own doc comment on what Monnify
// sends beyond successful-payment notifications) - not an error, just
// nothing for the caller to do.
func (a *Adapter) ParseWebhookEvent(body []byte) (*provider.PaymentEvent, error) {
	payload, err := DecodeWebhookPayload(body)
	if err != nil {
		return nil, err
	}

	if payload.EventType != "SUCCESSFUL_TRANSACTION" || payload.EventData.PaymentStatus != "PAID" {
		return nil, nil
	}

	return &provider.PaymentEvent{
		PaymentReference: payload.EventData.PaymentReference,
		AccountReference: payload.EventData.Product.Reference,
		Amount:           payload.EventData.Amount,
		Status:           provider.StatusPaid,
	}, nil
}

func normalizeStatus(monnifyStatus string) provider.PaymentStatus {
	if monnifyStatus == "PAID" {
		return provider.StatusPaid
	}
	return provider.StatusPending
}
