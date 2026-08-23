package paystack

import (
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/JpEbuka/opay/internal/provider"
)

func TestAdapter_Name(t *testing.T) {
	a := NewAdapter(NewClient("key", "https://api.paystack.co"), "wema-bank")
	if a.Name() != "paystack" {
		t.Errorf("Name() = %q, want paystack", a.Name())
	}
}

func TestAdapter_ParseWebhookEvent_SuccessfulDedicatedNubanCharge(t *testing.T) {
	a := NewAdapter(NewClient("key", "https://api.paystack.co"), "wema-bank")
	body := []byte(`{
		"event": "charge.success",
		"data": {
			"reference": "ref-1",
			"status": "success",
			"amount": 500000,
			"authorization": {"channel": "dedicated_nuban"},
			"customer": {"customer_code": "CUS_1", "metadata": {"account_reference": "user-1"}}
		}
	}`)

	event, err := a.ParseWebhookEvent(body)
	if err != nil {
		t.Fatalf("ParseWebhookEvent: %v", err)
	}
	if event == nil {
		t.Fatal("event = nil, want a parsed PaymentEvent")
	}
	if event.PaymentReference != "ref-1" {
		t.Errorf("PaymentReference = %q, want ref-1", event.PaymentReference)
	}
	if event.AccountReference != "user-1" {
		t.Errorf("AccountReference = %q, want user-1 (from customer.metadata)", event.AccountReference)
	}
	if event.Amount != 5000 {
		t.Errorf("Amount = %v, want 5000 (500000 kobo / 100)", event.Amount)
	}
	if event.Status != provider.StatusPaid {
		t.Errorf("Status = %q, want StatusPaid", event.Status)
	}
}

func TestAdapter_ParseWebhookEvent_IgnoresNonChargeSuccessEvents(t *testing.T) {
	a := NewAdapter(NewClient("key", "https://api.paystack.co"), "wema-bank")
	body := []byte(`{"event": "transfer.success", "data": {"status": "success", "authorization": {"channel": "dedicated_nuban"}}}`)

	event, err := a.ParseWebhookEvent(body)
	if err != nil {
		t.Fatalf("ParseWebhookEvent: %v", err)
	}
	if event != nil {
		t.Errorf("event = %+v, want nil for a non-charge.success event", event)
	}
}

func TestAdapter_ParseWebhookEvent_IgnoresNonDedicatedNubanCharges(t *testing.T) {
	a := NewAdapter(NewClient("key", "https://api.paystack.co"), "wema-bank")
	// A card charge, not a bank-transfer-into-dedicated-account deposit -
	// this integration only funds wallets via DVA, so a card charge
	// (channel "card") must be ignored even though the event name matches.
	body := []byte(`{"event": "charge.success", "data": {"status": "success", "authorization": {"channel": "card"}}}`)

	event, err := a.ParseWebhookEvent(body)
	if err != nil {
		t.Fatalf("ParseWebhookEvent: %v", err)
	}
	if event != nil {
		t.Errorf("event = %+v, want nil for a non-dedicated_nuban channel", event)
	}
}

func TestAdapter_ParseWebhookEvent_IgnoresNonSuccessStatus(t *testing.T) {
	a := NewAdapter(NewClient("key", "https://api.paystack.co"), "wema-bank")
	body := []byte(`{"event": "charge.success", "data": {"status": "abandoned", "authorization": {"channel": "dedicated_nuban"}}}`)

	event, err := a.ParseWebhookEvent(body)
	if err != nil {
		t.Fatalf("ParseWebhookEvent: %v", err)
	}
	if event != nil {
		t.Errorf("event = %+v, want nil for a non-success status", event)
	}
}

func TestAdapter_CreateVirtualAccount_CreatesCustomerThenDedicatedAccount(t *testing.T) {
	var sawCustomerBody, sawAccountBody []byte
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		buf, _ := io.ReadAll(r.Body)
		switch r.URL.Path {
		case "/customer":
			sawCustomerBody = buf
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"status": true, "message": "ok", "data": {"customer_code": "CUS_1", "email": "a@b.com"}}`))
		case "/dedicated_account":
			sawAccountBody = buf
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"status": true, "message": "ok",
				"data": {
					"account_number": "1234567890",
					"account_name": "Test User",
					"bank": {"name": "Wema Bank", "slug": "wema-bank"},
					"customer": {"customer_code": "CUS_1"}
				}
			}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
		}
	}))
	defer server.Close()

	a := NewAdapter(NewClient("key", server.URL), "wema-bank")
	account, err := a.CreateVirtualAccount(t.Context(), provider.CreateVirtualAccountParams{
		UserID:           "user-1",
		AccountReference: "user-1",
		AccountName:      "Test User",
		CustomerEmail:    "a@b.com",
		CustomerName:     "Test User",
	})
	if err != nil {
		t.Fatalf("CreateVirtualAccount: %v", err)
	}

	if account.AccountNumber != "1234567890" || account.BankName != "Wema Bank" || account.ProviderRef != "CUS_1" {
		t.Errorf("account = %+v, unexpected fields", account)
	}
	if len(sawCustomerBody) == 0 || len(sawAccountBody) == 0 {
		t.Fatal("expected both /customer and /dedicated_account to be called")
	}
}

func TestAdapter_VerifyTransaction_MapsStatusAndAmount(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"status": true, "message": "ok",
			"data": {
				"reference": "ref-1",
				"status": "success",
				"amount": 250000,
				"customer": {"customer_code": "CUS_1", "metadata": {"account_reference": "user-1"}}
			}
		}`))
	}))
	defer server.Close()

	a := NewAdapter(NewClient("key", server.URL), "wema-bank")
	event, err := a.VerifyTransaction(t.Context(), "ref-1")
	if err != nil {
		t.Fatalf("VerifyTransaction: %v", err)
	}
	if event.Status != provider.StatusPaid {
		t.Errorf("Status = %q, want StatusPaid", event.Status)
	}
	if event.Amount != 2500 {
		t.Errorf("Amount = %v, want 2500 (250000 kobo / 100)", event.Amount)
	}
	if event.AccountReference != "user-1" {
		t.Errorf("AccountReference = %q, want user-1", event.AccountReference)
	}
}

func TestAdapter_SearchPaidTransactions_MapsEveryEntry(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"status": true,
			"data": [
				{"reference": "ref-1", "status": "success", "amount": 100000, "customer": {"customer_code": "CUS_1", "metadata": {"account_reference": "user-1"}}},
				{"reference": "ref-2", "status": "success", "amount": 200000, "customer": {"customer_code": "CUS_2", "metadata": {"account_reference": "user-2"}}}
			]
		}`))
	}))
	defer server.Close()

	a := NewAdapter(NewClient("key", server.URL), "wema-bank")
	events, err := a.SearchPaidTransactions(t.Context(), time.Now().Add(-24*time.Hour), time.Now())
	if err != nil {
		t.Fatalf("SearchPaidTransactions: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("len(events) = %d, want 2", len(events))
	}
	if events[0].AccountReference != "user-1" || events[1].AccountReference != "user-2" {
		t.Errorf("events = %+v, unexpected account references", events)
	}
}

func TestNormalizeStatus(t *testing.T) {
	tests := []struct {
		in   string
		want provider.PaymentStatus
	}{
		{"success", provider.StatusPaid},
		{"failed", provider.StatusFailed},
		{"abandoned", provider.StatusFailed},
		{"pending", provider.StatusPending},
		{"", provider.StatusPending},
	}
	for _, tt := range tests {
		if got := normalizeStatus(tt.in); got != tt.want {
			t.Errorf("normalizeStatus(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
