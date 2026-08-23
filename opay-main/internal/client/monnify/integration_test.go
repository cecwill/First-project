//go:build integration

// Real, credential-gated tests against Monnify's own sandbox
// (https://sandbox.monnify.com) - proof this integration actually talks
// to Monnify, not just that it satisfies a mock. Excluded from the
// default `go test ./...` run via the integration build tag; run with
// `go test -tags=integration ./internal/client/monnify/...` and
// MONNIFY_API_KEY/MONNIFY_SECRET_KEY/MONNIFY_CONTRACT_CODE/MONNIFY_BASE_URL
// set to real sandbox credentials (see .env.example). Skips, rather than
// fails, if those aren't set - so an accidental CI run with no secrets
// doesn't red the build.
package monnify

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/JpEbuka/opay/internal/provider"
)

func newIntegrationClient(t *testing.T) *MonnifyClient {
	t.Helper()

	apiKey := os.Getenv("MONNIFY_API_KEY")
	secretKey := os.Getenv("MONNIFY_SECRET_KEY")
	contractCode := os.Getenv("MONNIFY_CONTRACT_CODE")
	baseURL := os.Getenv("MONNIFY_BASE_URL")

	if apiKey == "" || secretKey == "" || contractCode == "" || baseURL == "" {
		t.Skip("MONNIFY_API_KEY/MONNIFY_SECRET_KEY/MONNIFY_CONTRACT_CODE/MONNIFY_BASE_URL not set - skipping real Monnify sandbox test")
	}

	return NewMonnifyClient(apiKey, secretKey, contractCode, baseURL)
}

func TestIntegration_Authenticate(t *testing.T) {
	client := newIntegrationClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	token, err := client.Authenticate(ctx)
	if err != nil {
		t.Fatalf("Authenticate against real Monnify sandbox: %v", err)
	}
	if token == "" {
		t.Fatal("Authenticate returned an empty access token from a real Monnify sandbox call")
	}
}

// TestIntegration_CreateReservedAccount exercises the raw client call
// Adapter.CreateVirtualAccount makes. Monnify's own docs say a
// customer's BVN/NIN must be supplied on this request - the adapter
// never sets CreateReservedAccountRequest.CustomerBvn today, so if this
// fails with a message mentioning BVN/NIN, that field needs wiring
// through provider.CreateVirtualAccountParams before this integration is
// production-safe, not just unit-test-green.
func TestIntegration_CreateReservedAccount(t *testing.T) {
	client := newIntegrationClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	token, err := client.Authenticate(ctx)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}

	ref := fmt.Sprintf("opay-integration-test-%d", time.Now().UnixNano())
	resp, err := client.CreateReservedAccount(ctx, token, CreateReservedAccountRequest{
		AccountReference: ref,
		AccountName:      "Opay Integration Test",
		CurrencyCode:     "NGN",
		// Monnify allows only one reserved account per customer (by
		// email) - a fixed literal here would collide with any other
		// test in this file that also reserves an account, so this is
		// unique per run, same as ref above.
		CustomerEmail:        fmt.Sprintf("opay-integration-test-%d@example.com", time.Now().UnixNano()),
		CustomerName:         "Opay Integration Test",
		GetAllAvailableBanks: true,
	})
	if err != nil {
		t.Fatalf("CreateReservedAccount against real Monnify sandbox: %v (if this mentions BVN/NIN, CreateReservedAccountRequest.CustomerBvn needs wiring through from provider.CreateVirtualAccountParams)", err)
	}

	if resp.ResponseBody.AccountNumber == "" || resp.ResponseBody.BankCode == "" {
		t.Fatalf("CreateReservedAccount returned an incomplete response: %+v", resp.ResponseBody)
	}
	t.Logf("created real Monnify sandbox reserved account %s at %s (%s)", resp.ResponseBody.AccountNumber, resp.ResponseBody.BankName, resp.ResponseBody.BankCode)
}

// TestIntegration_Adapter_CreateVirtualAccount exercises the exact path
// cmd/main.go wires into VirtualAccountService - provider.Provider, not
// the raw MonnifyClient - so this is the closest thing to proving
// production code actually reaches Monnify successfully end to end.
func TestIntegration_Adapter_CreateVirtualAccount(t *testing.T) {
	client := newIntegrationClient(t)
	adapter := NewAdapter(client)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	ref := fmt.Sprintf("opay-integration-test-%d", time.Now().UnixNano())
	account, err := adapter.CreateVirtualAccount(ctx, provider.CreateVirtualAccountParams{
		UserID:           "integration-test-user",
		AccountReference: ref,
		AccountName:      "Opay Integration Test",
		// Unique per run - see TestIntegration_CreateReservedAccount's own
		// comment on why a fixed literal email collides here.
		CustomerEmail: fmt.Sprintf("opay-integration-test-%d@example.com", time.Now().UnixNano()),
		CustomerName:  "Opay Integration Test",
	})
	if err != nil {
		t.Fatalf("Adapter.CreateVirtualAccount against real Monnify sandbox: %v", err)
	}
	if account.AccountNumber == "" || account.ProviderRef == "" {
		t.Fatalf("Adapter.CreateVirtualAccount returned an incomplete account: %+v", account)
	}
	t.Logf("Adapter created real Monnify account %s (ref %s)", account.AccountNumber, account.ProviderRef)
}

func TestIntegration_VerifyTransaction_UnknownReferenceReturnsError(t *testing.T) {
	client := newIntegrationClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()

	token, err := client.Authenticate(ctx)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}

	// A reference that has never existed - proves this call actually
	// reaches Monnify's real API and gets a real rejection, not a mock
	// silently returning success.
	_, err = client.VerifyTransaction(ctx, token, fmt.Sprintf("opay-integration-test-nonexistent-%d", time.Now().UnixNano()))
	if err == nil {
		t.Fatal("VerifyTransaction for a reference that was never created returned no error - expected Monnify to reject it")
	}
	t.Logf("Monnify correctly rejected an unknown reference: %v", err)
}

func TestIntegration_SearchTransactions(t *testing.T) {
	client := newIntegrationClient(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()

	token, err := client.Authenticate(ctx)
	if err != nil {
		t.Fatalf("Authenticate: %v", err)
	}

	to := time.Now().UTC()
	from := to.Add(-7 * 24 * time.Hour)
	txns, err := client.SearchTransactions(ctx, token, from, to)
	if err != nil {
		t.Fatalf("SearchTransactions against real Monnify sandbox: %v (see this method's own FLAG comment - this is exactly the unverified contract it warns about)", err)
	}
	t.Logf("Monnify sandbox search returned %d transaction(s) in the last 7 days", len(txns))
}
