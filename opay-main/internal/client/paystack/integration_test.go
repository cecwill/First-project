//go:build integration

// Real, credential-gated tests against Paystack's live API using a test
// secret key (Paystack has no separate sandbox host - test mode is
// selected by which key you use: sk_test_... vs sk_live_...) - proof
// this integration actually talks to Paystack, not just that it
// satisfies a mock. Excluded from the default `go test ./...` run via
// the integration build tag; run with
// `go test -tags=integration ./internal/client/paystack/...` and
// PAYSTACK_SECRET_KEY set to a real sk_test_ key (see .env.example).
// Skips, rather than fails, if that isn't set - so an accidental CI run
// with no secrets doesn't red the build.
package paystack

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/JpEbuka/opay/internal/provider"
)

func newIntegrationClient(t *testing.T) *Client {
	t.Helper()

	secretKey := os.Getenv("PAYSTACK_SECRET_KEY")
	if secretKey == "" {
		t.Skip("PAYSTACK_SECRET_KEY not set - skipping real Paystack test-mode integration test")
	}

	baseURL := os.Getenv("PAYSTACK_BASE_URL")
	if baseURL == "" {
		baseURL = "https://api.paystack.co"
	}

	return NewClient(secretKey, baseURL)
}

func TestIntegration_CreateCustomer(t *testing.T) {
	client := newIntegrationClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	// Paystack rejects .test (RFC 2606 reserved TLD) as "not a valid
	// email" - confirmed against the real API - example.com passes its
	// validation instead.
	email := fmt.Sprintf("opay-integration-test-%d@example.com", time.Now().UnixNano())
	resp, err := client.CreateCustomer(ctx, CreateCustomerRequest{
		Email:     email,
		FirstName: "Opay",
		LastName:  "IntegrationTest",
	})
	if err != nil {
		t.Fatalf("CreateCustomer against real Paystack API: %v", err)
	}
	if resp.Data.CustomerCode == "" {
		t.Fatalf("CreateCustomer returned an empty customer_code: %+v", resp.Data)
	}
	t.Logf("created real Paystack customer %s", resp.Data.CustomerCode)
}

// TestIntegration_CreateDedicatedAccount exercises the second half of the
// two-call flow Adapter.CreateVirtualAccount performs. Paystack's docs
// (paystack.com/docs/payments/test-payments/) require preferred_bank
// "test-bank" for a test secret key - the real bank slugs this repo's
// config.PAYSTACK_PREFERRED_BANK defaults to (wema-bank) are live-mode
// only and will be rejected here, so this deliberately overrides it
// rather than reusing that config value.
func TestIntegration_CreateDedicatedAccount(t *testing.T) {
	client := newIntegrationClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	// Paystack rejects .test (RFC 2606 reserved TLD) as "not a valid
	// email" - confirmed against the real API - example.com passes its
	// validation instead.
	email := fmt.Sprintf("opay-integration-test-%d@example.com", time.Now().UnixNano())
	customer, err := client.CreateCustomer(ctx, CreateCustomerRequest{
		Email:     email,
		FirstName: "Opay",
		LastName:  "IntegrationTest",
	})
	if err != nil {
		t.Fatalf("CreateCustomer against real Paystack API: %v", err)
	}

	preferredBank := os.Getenv("PAYSTACK_TEST_PREFERRED_BANK")
	if preferredBank == "" {
		preferredBank = "test-bank"
	}

	resp, err := client.CreateDedicatedAccount(ctx, CreateDedicatedAccountRequest{
		Customer:      customer.Data.CustomerCode,
		PreferredBank: preferredBank,
	})
	if err != nil {
		t.Fatalf("CreateDedicatedAccount against real Paystack API: %v (test mode requires preferred_bank=%q, not a live-mode bank slug - see https://paystack.com/docs/payments/test-payments/)", err, preferredBank)
	}
	if resp.Data.AccountNumber == "" {
		t.Fatalf("CreateDedicatedAccount returned an incomplete response: %+v", resp.Data)
	}
	t.Logf("created real Paystack dedicated account %s at %s", resp.Data.AccountNumber, resp.Data.Bank.Name)
}

// TestIntegration_Adapter_CreateVirtualAccount exercises the exact path
// cmd/main.go wires into VirtualAccountService - provider.Provider, not
// the raw Client - so this is the closest thing to proving production
// code actually reaches Paystack successfully end to end. Uses
// PAYSTACK_TEST_PREFERRED_BANK/"test-bank" the same way the raw-client
// test above does, since the adapter is constructed with whatever
// preferred bank this test passes in, not config.PAYSTACK_PREFERRED_BANK.
func TestIntegration_Adapter_CreateVirtualAccount(t *testing.T) {
	client := newIntegrationClient(t)

	preferredBank := os.Getenv("PAYSTACK_TEST_PREFERRED_BANK")
	if preferredBank == "" {
		preferredBank = "test-bank"
	}
	adapter := NewAdapter(client, preferredBank)

	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	ref := fmt.Sprintf("opay-integration-test-%d", time.Now().UnixNano())
	// Paystack rejects .test (RFC 2606 reserved TLD) as "not a valid
	// email" - confirmed against the real API - example.com passes its
	// validation instead.
	email := fmt.Sprintf("opay-integration-test-%d@example.com", time.Now().UnixNano())
	account, err := adapter.CreateVirtualAccount(ctx, provider.CreateVirtualAccountParams{
		UserID:           "integration-test-user",
		AccountReference: ref,
		AccountName:      "Opay Integration Test",
		CustomerEmail:    email,
		CustomerName:     "Opay IntegrationTest",
	})
	if err != nil {
		t.Fatalf("Adapter.CreateVirtualAccount against real Paystack API: %v", err)
	}
	if account.AccountNumber == "" || account.ProviderRef == "" {
		t.Fatalf("Adapter.CreateVirtualAccount returned an incomplete account: %+v", account)
	}
	t.Logf("Adapter created real Paystack account %s (ref %s)", account.AccountNumber, account.ProviderRef)
}

func TestIntegration_VerifyTransaction_UnknownReferenceReturnsError(t *testing.T) {
	client := newIntegrationClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	_, err := client.VerifyTransaction(ctx, fmt.Sprintf("opay-integration-test-nonexistent-%d", time.Now().UnixNano()))
	if err == nil {
		t.Fatal("VerifyTransaction for a reference that was never created returned no error - expected Paystack to reject it")
	}
	t.Logf("Paystack correctly rejected an unknown reference: %v", err)
}

func TestIntegration_SearchTransactions(t *testing.T) {
	client := newIntegrationClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	to := time.Now().UTC()
	from := to.Add(-7 * 24 * time.Hour)
	txns, err := client.SearchTransactions(ctx, from, to)
	if err != nil {
		t.Fatalf("SearchTransactions against real Paystack API: %v (see this method's own FLAG comment - this is exactly the unverified contract it warns about)", err)
	}
	t.Logf("Paystack search returned %d transaction(s) in the last 7 days", len(txns))
}
