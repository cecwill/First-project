package monnify

import (
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func TestSearchTransactions_ParsesPaidTransactions(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.URL.Query().Get("paymentStatus"); got != "PAID" {
			t.Errorf("paymentStatus query param = %q, want PAID", got)
		}
		if auth := r.Header.Get("Authorization"); auth != "Bearer test-token" {
			t.Errorf("Authorization header = %q, want Bearer test-token", auth)
		}
		// Real Monnify entries carry the payer's email under customerDTO,
		// not a product/reference field - see SearchedTransaction's own
		// doc comment for why.
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"requestSuccessful": true,
			"responseMessage": "success",
			"responseBody": {
				"content": [
					{"paymentReference": "ref-1", "paymentStatus": "PAID", "amount": 5000, "customerDTO": {"email": "depositor@example.com"}}
				]
			}
		}`))
	}))
	defer server.Close()

	client := NewMonnifyClient("api-key", "secret-key", "contract-code", server.URL)
	from := time.Now().Add(-24 * time.Hour)
	to := time.Now()
	got, err := client.SearchTransactions(t.Context(), "test-token", from, to)
	if err != nil {
		t.Fatalf("SearchTransactions: %v", err)
	}

	if len(got) != 1 {
		t.Fatalf("len(got) = %d, want 1", len(got))
	}
	if got[0].PaymentReference != "ref-1" || got[0].Amount != 5000 || got[0].CustomerDTO.Email != "depositor@example.com" {
		t.Errorf("got[0] = %+v, want {ref-1 PAID 5000 {depositor@example.com}}", got[0])
	}
}

// TestSearchTransactions_SendsFromToAsEpochMilliseconds guards the actual
// bug fix: Monnify's real sandbox rejects from/to as a date string (see
// this method's own doc comment) - a regression back to a date-string
// format would only surface against the real API, not this fake server,
// so this pins the request shape directly.
func TestSearchTransactions_SendsFromToAsEpochMilliseconds(t *testing.T) {
	var gotFrom, gotTo string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotFrom = r.URL.Query().Get("from")
		gotTo = r.URL.Query().Get("to")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"requestSuccessful": true, "responseMessage": "success", "responseBody": {"content": []}}`))
	}))
	defer server.Close()

	client := NewMonnifyClient("api-key", "secret-key", "contract-code", server.URL)
	from := time.Date(2026, 7, 30, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 8, 6, 0, 0, 0, 0, time.UTC)
	if _, err := client.SearchTransactions(t.Context(), "test-token", from, to); err != nil {
		t.Fatalf("SearchTransactions: %v", err)
	}

	wantFrom := strconv.FormatInt(from.UnixMilli(), 10)
	wantTo := strconv.FormatInt(to.UnixMilli(), 10)
	if gotFrom != wantFrom || gotTo != wantTo {
		t.Errorf("from/to query params = %q/%q, want %q/%q (epoch milliseconds)", gotFrom, gotTo, wantFrom, wantTo)
	}
}

func TestSearchTransactions_UnsuccessfulRequestReturnsError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"requestSuccessful": false, "responseMessage": "unauthorized"}`))
	}))
	defer server.Close()

	client := NewMonnifyClient("api-key", "secret-key", "contract-code", server.URL)
	_, err := client.SearchTransactions(t.Context(), "bad-token", time.Now().Add(-24*time.Hour), time.Now())
	if err == nil {
		t.Fatal("SearchTransactions() error = nil, want an error when Monnify reports requestSuccessful:false")
	}
}
