package monnify

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// SearchTransactions lists the merchant's transactions with paymentStatus
// PAID between from and to (both inclusive, UTC) - used by the
// reconciliation job to find deposits whose webhook never arrived.
//
// Verified against a real Monnify sandbox response (see
// internal/client/monnify/integration_test.go): from/to must be epoch
// milliseconds, not a date string - a plain "2006-01-02" (or any other
// date-string format) is rejected outright with "Invalid value ... for
// field 'from'". This was caught by running the real sandbox call, not
// by reading the docs, which don't clearly state this.
func (c *MonnifyClient) SearchTransactions(ctx context.Context, token string, from, to time.Time) ([]SearchedTransaction, error) {
	query := url.Values{}
	query.Set("page", "0")
	query.Set("size", "100")
	query.Set("paymentStatus", "PAID")
	query.Set("from", strconv.FormatInt(from.UnixMilli(), 10))
	query.Set("to", strconv.FormatInt(to.UnixMilli(), 10))

	reqURL := c.baseURL + "/api/v1/transactions/search?" + query.Encode()

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("Authorization", "Bearer "+token)

	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()

	respBody, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, err
	}

	var searchResp searchTransactionsResponse
	if err := json.Unmarshal(respBody, &searchResp); err != nil {
		return nil, fmt.Errorf("decode search response: %w", err)
	}
	if !searchResp.RequestSuccessful {
		return nil, errors.New(searchResp.ResponseMessage)
	}

	return searchResp.ResponseBody.Content, nil
}

type searchTransactionsResponse struct {
	RequestSuccessful bool   `json:"requestSuccessful"`
	ResponseMessage   string `json:"responseMessage"`
	ResponseBody      struct {
		Content []SearchedTransaction `json:"content"`
	} `json:"responseBody"`
}

// SearchedTransaction mirrors the fields WebhookPayload.EventData carries
// that reconciliation actually needs.
//
// Confirmed against a real sandbox response: a /transactions/search
// entry has no "product" object at all - unlike the real-time webhook
// payload (WebhookPayload.EventData.Product.Reference), which does carry
// the reserved account's reference and is unaffected by this. The only
// identifier here for which customer paid is customerDTO.email -
// Adapter.SearchPaidTransactions surfaces it as provider.PaymentEvent.
// CustomerEmail, and ReconciliationService resolves it back to a user ID
// before crediting (see that service's own doc comment).
type SearchedTransaction struct {
	PaymentReference string  `json:"paymentReference"`
	PaymentStatus    string  `json:"paymentStatus"`
	Amount           float64 `json:"amount"`
	CustomerDTO      struct {
		Email string `json:"email"`
	} `json:"customerDTO"`
}
