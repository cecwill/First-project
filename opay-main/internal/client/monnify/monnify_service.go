package monnify

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
)

type MonnifyClient struct {
	apiKey       string
	secretKey    string
	contractCode string
	baseURL      string
	httpClient   *http.Client
}

func NewMonnifyClient(
	apiKey,
	secretKey,
	contractCode,
	baseURL string,
) *MonnifyClient {
	return &MonnifyClient{
		apiKey:       apiKey,
		secretKey:    secretKey,
		contractCode: contractCode,
		baseURL:      baseURL,
		httpClient:   &http.Client{},
	}
}

func (c *MonnifyClient) Authenticate(ctx context.Context) (string, error) {

	url := c.baseURL + "/api/v1/auth/login"

	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		url,
		nil,
	)
	if err != nil {
		return "", err
	}

	auth := base64.StdEncoding.EncodeToString(
		[]byte(c.apiKey + ":" + c.secretKey),
	)

	req.Header.Set("Authorization", "Basic "+auth)

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()

	var authResp AuthResponse

	if err := json.NewDecoder(resp.Body).Decode(&authResp); err != nil {
		return "", err
	}

	return authResp.ResponseBody.AccessToken, nil
}

func (c *MonnifyClient) CreateReservedAccount(
	ctx context.Context,
	token string,
	req CreateReservedAccountRequest,
) (*CreateReservedAccountResponse, error) {

	url := c.baseURL + "/api/v1/bank-transfer/reserved-accounts"

	req.ContractCode = c.contractCode

	body, err := json.Marshal(req)
	if err != nil {
		return nil, err
	}

	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		url,
		bytes.NewBuffer(body),
	)
	if err != nil {
		return nil, err
	}

	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")

	response, err := c.httpClient.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()

	respBody, err := io.ReadAll(response.Body)
	if err != nil {
		return nil, err
	}

	var reservedAccountResp CreateReservedAccountResponse

	if err := json.Unmarshal(respBody, &reservedAccountResp); err != nil {
		return nil, err
	}

	// Logged after decoding, and only the outcome - not the raw body,
	// which carries the customer's name/email (see CreateReservedAccountRequest)
	// and shouldn't land unredacted in application logs.
	log.Printf("Monnify create reserved account: requestSuccessful=%v responseCode=%s",
		reservedAccountResp.RequestSuccessful, reservedAccountResp.ResponseCode)

	if !reservedAccountResp.RequestSuccessful {
		return nil, errors.New(reservedAccountResp.ResponseMessage)
	}

	return &reservedAccountResp, nil
}

func (c *MonnifyClient) VerifyTransaction(
	ctx context.Context,
	token string,
	paymentReference string,
) (*VerifyTransactionResponse, error) {

	url := c.baseURL + "/api/v2/merchant/transactions/query?paymentReference=" + paymentReference

	request, err := http.NewRequestWithContext(
		ctx,
		http.MethodGet,
		url,
		nil,
	)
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

	var verifyResp VerifyTransactionResponse

	if err := json.Unmarshal(respBody, &verifyResp); err != nil {
		return nil, err
	}

	// Logged after decoding, and only the outcome - not the raw body,
	// which carries the customer's name/email (see VerifyTransactionResponse)
	// and shouldn't land unredacted in application logs.
	log.Printf("Monnify verify transaction: paymentReference=%s requestSuccessful=%v paymentStatus=%s",
		paymentReference, verifyResp.RequestSuccessful, verifyResp.ResponseBody.PaymentStatus)

	if !verifyResp.RequestSuccessful {
		return nil, errors.New(verifyResp.ResponseMessage)
	}

	return &verifyResp, nil
}
