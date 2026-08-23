package monnify

type AuthResponse struct {
	RequestSuccessful bool   `json:"requestSuccessful"`
	ResponseMessage   string `json:"responseMessage"`
	ResponseCode      string `json:"responseCode"`
	ResponseBody      struct {
		AccessToken string `json:"accessToken"`
		ExpiresIn   int64  `json:"expiresIn"`
	} `json:"responseBody"`
}

type CreateReservedAccountRequest struct {
	AccountReference     string `json:"accountReference"`
	AccountName          string `json:"accountName"`
	CurrencyCode         string `json:"currencyCode"`
	ContractCode         string `json:"contractCode"`
	CustomerEmail        string `json:"customerEmail"`
	CustomerName         string `json:"customerName"`
	CustomerBvn          string `json:"customerBvn,omitempty"`
	GetAllAvailableBanks bool   `json:"getAllAvailableBanks,omitempty"`
}

type CreateReservedAccountResponse struct {
	RequestSuccessful bool   `json:"requestSuccessful"`
	ResponseMessage   string `json:"responseMessage"`
	ResponseCode      string `json:"responseCode"`
	ResponseBody      struct {
		AccountNumber        string `json:"accountNumber"`
		AccountName          string `json:"accountName"`
		BankCode             string `json:"bankCode"`
		BankName             string `json:"bankName"`
		ReservationReference string `json:"reservationReference"`
	} `json:"responseBody"`
}

type VerifyTransactionResponse struct {
	RequestSuccessful bool   `json:"requestSuccessful"`
	ResponseMessage   string `json:"responseMessage"`
	ResponseCode      string `json:"responseCode"`
	ResponseBody      struct {
		PaymentReference     string  `json:"paymentReference"`
		TransactionReference string  `json:"transactionReference"`
		PaymentStatus        string  `json:"paymentStatus"`
		AmountPaid           float64 `json:"amountPaid"`
		SettlementAmount     float64 `json:"settlementAmount"`
		PaymentDescription   string  `json:"paymentDescription"`
		CustomerEmail        string  `json:"customerEmail"`
		CustomerName         string  `json:"customerName"`
		AccountReference     string  `json:"accountReference"`
		AccountNumber        string  `json:"accountNumber"`
		BankName             string  `json:"bankName"`
	} `json:"responseBody"`
}
