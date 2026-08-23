package paystack

import (
	"context"
	"time"

	"github.com/JpEbuka/opay/internal/provider"
)

// Adapter wraps Client to satisfy provider.Provider - see this package's
// own doc comment for why nothing outside this file is allowed to know
// Paystack's specific shapes.
type Adapter struct {
	client        *Client
	preferredBank string
}

// preferredBank is a Paystack bank slug (e.g. "wema-bank",
// "titan-paystack") - see config.PAYSTACK_PREFERRED_BANK.
func NewAdapter(client *Client, preferredBank string) *Adapter {
	return &Adapter{client: client, preferredBank: preferredBank}
}

func (a *Adapter) Name() string { return "paystack" }

// CreateVirtualAccount is two Paystack calls where Monnify only needs
// one: Paystack requires a customer record before a Dedicated Virtual
// Account can be attached to it. params.AccountReference is stashed in
// the customer's metadata so it comes back on every transaction tied to
// this customer (verify, search, webhook alike) - see
// VerifyTransactionResponse's own doc comment for why that avoids a
// separate reverse lookup.
func (a *Adapter) CreateVirtualAccount(ctx context.Context, params provider.CreateVirtualAccountParams) (*provider.VirtualAccount, error) {
	customer, err := a.client.CreateCustomer(ctx, CreateCustomerRequest{
		Email:     params.CustomerEmail,
		FirstName: params.CustomerName,
		Metadata:  map[string]string{"account_reference": params.AccountReference},
	})
	if err != nil {
		return nil, err
	}

	account, err := a.client.CreateDedicatedAccount(ctx, CreateDedicatedAccountRequest{
		Customer:      customer.Data.CustomerCode,
		PreferredBank: a.preferredBank,
	})
	if err != nil {
		return nil, err
	}

	return &provider.VirtualAccount{
		AccountNumber: account.Data.AccountNumber,
		AccountName:   account.Data.AccountName,
		BankName:      account.Data.Bank.Name,
		BankCode:      account.Data.Bank.Slug,
		ProviderRef:   customer.Data.CustomerCode,
	}, nil
}

func (a *Adapter) VerifyTransaction(ctx context.Context, paymentReference string) (*provider.PaymentEvent, error) {
	resp, err := a.client.VerifyTransaction(ctx, paymentReference)
	if err != nil {
		return nil, err
	}

	return &provider.PaymentEvent{
		PaymentReference: resp.Data.Reference,
		AccountReference: resp.Data.Customer.Metadata["account_reference"],
		Amount:           float64(resp.Data.AmountKobo) / 100,
		Status:           normalizeStatus(resp.Data.Status),
	}, nil
}

func (a *Adapter) SearchPaidTransactions(ctx context.Context, from, to time.Time) ([]provider.PaymentEvent, error) {
	txns, err := a.client.SearchTransactions(ctx, from, to)
	if err != nil {
		return nil, err
	}

	events := make([]provider.PaymentEvent, 0, len(txns))
	for _, t := range txns {
		events = append(events, provider.PaymentEvent{
			PaymentReference: t.Reference,
			AccountReference: t.Customer.Metadata["account_reference"],
			Amount:           float64(t.AmountKobo) / 100,
			Status:           normalizeStatus(t.Status),
		})
	}
	return events, nil
}

func (a *Adapter) SignatureHeader() string { return WebhookSignatureHeader }

func (a *Adapter) VerifyWebhookSignature(body []byte, signature string) bool {
	return VerifyWebhookSignature(body, signature, a.client.secretKey)
}

// ParseWebhookEvent returns (nil, nil) for any event this integration
// doesn't act on - anything other than a successful dedicated-virtual-
// account deposit (see WebhookPayload's own doc comment on why Channel is
// checked, not just Event).
func (a *Adapter) ParseWebhookEvent(body []byte) (*provider.PaymentEvent, error) {
	payload, err := DecodeWebhookPayload(body)
	if err != nil {
		return nil, err
	}

	if payload.Event != "charge.success" || payload.Data.Authorization.Channel != "dedicated_nuban" || payload.Data.Status != "success" {
		return nil, nil
	}

	return &provider.PaymentEvent{
		PaymentReference: payload.Data.Reference,
		AccountReference: payload.Data.Customer.Metadata["account_reference"],
		Amount:           float64(payload.Data.AmountKobo) / 100,
		Status:           provider.StatusPaid,
	}, nil
}

func normalizeStatus(paystackStatus string) provider.PaymentStatus {
	if paystackStatus == "success" {
		return provider.StatusPaid
	}
	if paystackStatus == "failed" || paystackStatus == "abandoned" {
		return provider.StatusFailed
	}
	return provider.StatusPending
}
