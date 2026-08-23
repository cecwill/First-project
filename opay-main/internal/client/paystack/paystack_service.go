package paystack

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"time"
)

// CreateCustomer - POST /customer. First step of provisioning a Dedicated
// Virtual Account: Paystack requires a customer record to attach the
// account to.
func (c *Client) CreateCustomer(ctx context.Context, req CreateCustomerRequest) (*CreateCustomerResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/customer", bytes.NewBuffer(body))
	if err != nil {
		return nil, err
	}
	c.authenticatedRequest(request)

	respBody, err := c.do(request)
	if err != nil {
		return nil, err
	}

	var resp CreateCustomerResponse
	if err := json.Unmarshal(respBody, &resp); err != nil {
		return nil, fmt.Errorf("decode create customer response: %w", err)
	}
	if !resp.Status {
		return nil, errors.New(resp.Message)
	}
	log.Printf("Paystack create customer: status=%v customerCode=%s", resp.Status, resp.Data.CustomerCode)
	return &resp, nil
}

// CreateDedicatedAccount - POST /dedicated_account. Second step: attaches
// a real bank account number to the customer created above.
func (c *Client) CreateDedicatedAccount(ctx context.Context, req CreateDedicatedAccountRequest) (*CreateDedicatedAccountResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	request, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/dedicated_account", bytes.NewBuffer(body))
	if err != nil {
		return nil, err
	}
	c.authenticatedRequest(request)

	respBody, err := c.do(request)
	if err != nil {
		return nil, err
	}

	var resp CreateDedicatedAccountResponse
	if err := json.Unmarshal(respBody, &resp); err != nil {
		return nil, fmt.Errorf("decode create dedicated account response: %w", err)
	}
	if !resp.Status {
		return nil, errors.New(resp.Message)
	}
	log.Printf("Paystack create dedicated account: status=%v bank=%s", resp.Status, resp.Data.Bank.Name)
	return &resp, nil
}

// VerifyTransaction - GET /transaction/verify/:reference. reference is
// URL-path-escaped, not query-encoded - Paystack's verify endpoint takes
// it as a path segment.
func (c *Client) VerifyTransaction(ctx context.Context, reference string) (*VerifyTransactionResponse, error) {
	reqURL := c.baseURL + "/transaction/verify/" + url.PathEscape(reference)

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, reqURL, nil)
	if err != nil {
		return nil, err
	}
	c.authenticatedRequest(request)

	respBody, err := c.do(request)
	if err != nil {
		return nil, err
	}

	var resp VerifyTransactionResponse
	if err := json.Unmarshal(respBody, &resp); err != nil {
		return nil, fmt.Errorf("decode verify transaction response: %w", err)
	}
	if !resp.Status {
		return nil, errors.New(resp.Message)
	}
	log.Printf("Paystack verify transaction: reference=%s status=%s", reference, resp.Data.Status)
	return &resp, nil
}

// SearchTransactions - GET /transaction, filtered to successful charges in
// [from, to]. FLAG: /transaction's exact query-param contract (from/to
// date format, status filter, pagination) is this integration's
// best-effort read of Paystack's documented API, not verified against a
// real response yet - if reconciliation silently finds nothing, check
// this first.
func (c *Client) SearchTransactions(ctx context.Context, from, to time.Time) ([]ListedTransaction, error) {
	const dateLayout = "2006-01-02"

	query := url.Values{}
	query.Set("status", "success")
	query.Set("from", from.Format(dateLayout))
	query.Set("to", to.Format(dateLayout))
	query.Set("perPage", "100")

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, c.baseURL+"/transaction?"+query.Encode(), nil)
	if err != nil {
		return nil, err
	}
	c.authenticatedRequest(request)

	respBody, err := c.do(request)
	if err != nil {
		return nil, err
	}

	var resp ListTransactionsResponse
	if err := json.Unmarshal(respBody, &resp); err != nil {
		return nil, fmt.Errorf("decode list transactions response: %w", err)
	}
	if !resp.Status {
		return nil, errors.New("paystack: list transactions request unsuccessful")
	}
	return resp.Data, nil
}

func (c *Client) do(req *http.Request) ([]byte, error) {
	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return io.ReadAll(resp.Body)
}
