package paystack

// CreateCustomerRequest/Response - POST /customer. Metadata carries
// AccountReference so it comes back attached to every transaction tied to
// this customer (webhook and search alike) without a separate reverse
// lookup - see ListedTransaction's own comment.
type CreateCustomerRequest struct {
	Email     string            `json:"email"`
	FirstName string            `json:"first_name"`
	LastName  string            `json:"last_name"`
	Metadata  map[string]string `json:"metadata,omitempty"`
}

type CreateCustomerResponse struct {
	Status  bool   `json:"status"`
	Message string `json:"message"`
	Data    struct {
		CustomerCode string `json:"customer_code"`
		Email        string `json:"email"`
	} `json:"data"`
}

// CreateDedicatedAccountRequest/Response - POST /dedicated_account.
// PreferredBank is a Paystack bank "slug" (e.g. "wema-bank",
// "titan-paystack") - see config.PAYSTACK_PREFERRED_BANK.
type CreateDedicatedAccountRequest struct {
	Customer      string `json:"customer"`
	PreferredBank string `json:"preferred_bank"`
}

type CreateDedicatedAccountResponse struct {
	Status  bool   `json:"status"`
	Message string `json:"message"`
	Data    struct {
		AccountNumber string `json:"account_number"`
		AccountName   string `json:"account_name"`
		ID            int64  `json:"id"`
		Bank          struct {
			Name string `json:"name"`
			Slug string `json:"slug"`
		} `json:"bank"`
		Customer struct {
			CustomerCode string `json:"customer_code"`
		} `json:"customer"`
	} `json:"data"`
}

// VerifyTransactionResponse - GET /transaction/verify/:reference. Amount
// is in kobo (Paystack's smallest currency unit - 1 naira = 100 kobo),
// unlike Monnify's AmountPaid which is already in naira - the adapter
// divides by 100 before this ever reaches provider.PaymentEvent, so
// nothing above the adapter needs to know either provider's unit.
type VerifyTransactionResponse struct {
	Status  bool   `json:"status"`
	Message string `json:"message"`
	Data    struct {
		Reference  string `json:"reference"`
		Status     string `json:"status"` // "success" | "failed" | "abandoned"
		AmountKobo int64  `json:"amount"`
		Customer   struct {
			CustomerCode string            `json:"customer_code"`
			Metadata     map[string]string `json:"metadata"`
		} `json:"customer"`
	} `json:"data"`
}

// ListTransactionsResponse - GET /transaction. ListedTransaction.
// Customer.Metadata carries AccountReference the same way
// VerifyTransactionResponse.Data.Customer.Metadata does, since both trace
// back to the same customer record created in CreateVirtualAccount.
type ListTransactionsResponse struct {
	Status bool                `json:"status"`
	Data   []ListedTransaction `json:"data"`
}

type ListedTransaction struct {
	Reference  string `json:"reference"`
	Status     string `json:"status"`
	AmountKobo int64  `json:"amount"`
	Customer   struct {
		CustomerCode string            `json:"customer_code"`
		Metadata     map[string]string `json:"metadata"`
	} `json:"customer"`
}
