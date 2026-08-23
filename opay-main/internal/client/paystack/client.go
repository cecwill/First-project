// Package paystack integrates Paystack's Dedicated Virtual Account API -
// this platform's second payment provider, alongside Monnify (see
// internal/client/monnify). Nothing outside this package and its own
// Adapter (adapter.go) knows Paystack's specific request/response shapes;
// everything above the adapter depends only on provider.Provider.
//
// FLAG, same discipline as the Monnify client: the request/response
// shapes below are this integration's best-effort read of Paystack's
// documented API, not verified against a real response from this
// account's own Paystack dashboard/sandbox yet. Verify before relying on
// this in production - see each file's own FLAG comment for what
// specifically to check first if something silently doesn't work.
package paystack

import (
	"net/http"
)

// Client is a thin, unauthenticated-by-default HTTP client for Paystack's
// API - unlike Monnify, Paystack uses one static secret key as a Bearer
// token on every request, no separate login/access-token exchange.
type Client struct {
	secretKey  string
	baseURL    string
	httpClient *http.Client
}

func NewClient(secretKey, baseURL string) *Client {
	return &Client{
		secretKey:  secretKey,
		baseURL:    baseURL,
		httpClient: &http.Client{},
	}
}

func (c *Client) authenticatedRequest(req *http.Request) {
	req.Header.Set("Authorization", "Bearer "+c.secretKey)
	req.Header.Set("Content-Type", "application/json")
}
