package service

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/JpEbuka/opay/internal/model"
	"github.com/JpEbuka/opay/internal/repository"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// uniqueViolationCode is Postgres' SQLSTATE for a unique-constraint
// violation - used to recognize the specific race where two deliveries of
// the same webhook (every provider integrated here retries on anything
// but a 2xx response) both pass the GetByReference pre-check and then
// race to INSERT; the loser hits
// transactions_service_type_service_reference_key rather than a real
// failure, and should be treated as "already processed" (still a 200 to
// the provider, not an error that triggers another retry).
const uniqueViolationCode = "23505"

// Narrow interfaces for what WebhookService actually needs from each
// collaborator - same reasoning as trip_settlement_service.go's own set
// (which walletFinder/transactionRecorder/txBeginner are reused from
// here): lets tests supply in-memory fakes instead of a real Postgres
// connection. *repository.WalletRepository/*repository.
// TransactionRepository/*repository.VirtualAccountRepository all already
// satisfy these structurally, zero changes needed there.

type walletCrediter interface {
	Credit(ctx context.Context, tx pgx.Tx, walletID string, amount float64) (balanceBefore, balanceAfter float64, err error)
}

type virtualAccountFinder interface {
	GetByUserIDAndProvider(ctx context.Context, userID string, providerName string) (*model.VirtualAccount, error)
}

// WebhookService credits a depositor's wallet for a confirmed payment -
// entirely provider-agnostic (see CreditDeposit's own doc comment): it
// never talks to Monnify, Paystack, or any other provider's API directly.
// Each provider's own webhook route (see handler.WebhookHandler, one
// instance per registered provider.Provider) verifies that provider's
// signature and normalizes its payload before ever calling in here, and
// ReconciliationService does the equivalent for its periodic sweep - this
// is the one place that actually moves money for a deposit, regardless of
// which provider or which path (webhook vs. sweep) produced the event.
type WebhookService struct {
	finder   transactionFinder
	recorder transactionRecorder
	wallets  walletFinder
	crediter walletCrediter
	accounts virtualAccountFinder
	db       txBeginner
}

func NewWebhookService(
	transactionRepo *repository.TransactionRepository,
	walletRepo *repository.WalletRepository,
	accountRepo *repository.VirtualAccountRepository,
	db txBeginner,
) *WebhookService {
	return &WebhookService{
		finder:   transactionRepo,
		recorder: transactionRepo,
		wallets:  walletRepo,
		crediter: walletRepo,
		accounts: accountRepo,
		db:       db,
	}
}

// CreditDeposit atomically credits the wallet behind accountReference's
// providerName account by amount for paymentReference. Callers -
// handler.WebhookHandler (after verifying that provider's webhook
// signature and, where the provider supports it, re-confirming PAID
// status against that provider's own API) and ReconciliationService
// (whose sweep results come directly from a provider's own authoritative
// search API) - are both responsible for having already confirmed this
// payment is real and PAID; this function trusts that and only re-checks
// idempotency, not payment status.
func (s *WebhookService) CreditDeposit(ctx context.Context, paymentReference, accountReference, providerName string, amount float64) error {
	providerName = strings.ToUpper(providerName)

	if existing, err := s.finder.GetByReference(ctx, paymentReference); err == nil && existing != nil {
		return nil
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("credit deposit: check existing transaction: %w", err)
	}

	// accountReference is the accountReference this service itself
	// supplied when the funded account was created - see
	// VirtualAccountRepository.GetByUserIDAndProvider's own doc comment
	// for why that makes (userID, provider) the right lookup key now that
	// each user has one account per provider, not a single account
	// overall.
	account, err := s.accounts.GetByUserIDAndProvider(ctx, accountReference, providerName)
	if err != nil {
		return fmt.Errorf("credit deposit: look up %s virtual account for %q: %w", providerName, accountReference, err)
	}

	wallet, err := s.wallets.GetByUserID(ctx, account.UserID)
	if err != nil {
		return fmt.Errorf("credit deposit: look up wallet for user %q: %w", account.UserID, err)
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("credit deposit: begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	// Gross amount: the depositor's wallet reflects exactly what they
	// paid in; the provider's own fee is a platform cost, not passed
	// through to the depositor.
	balanceBefore, balanceAfter, err := s.crediter.Credit(ctx, tx, wallet.WalletID, amount)
	if err != nil {
		return fmt.Errorf("credit deposit: credit wallet: %w", err)
	}

	txn := &model.Transaction{
		WalletID:          wallet.WalletID,
		Amount:            int64(amount * 100),
		Type:              "credit",
		Reference:         paymentReference,
		BalanceBefore:     balanceBefore,
		BalanceAfter:      balanceAfter,
		ProviderAccountID: account.ProviderAccountID,
		PaymentProvider:   providerName,
		Status:            "success",
		ServiceType:       "deposit",
		ServiceReference:  paymentReference,
	}
	if err := s.recorder.Create(ctx, tx, txn); err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == uniqueViolationCode {
			// Lost the race to a concurrent caller crediting the same
			// paymentReference (webhook vs. reconciliation, or two
			// concurrent webhook deliveries) - that caller already
			// credited the wallet; this one is done, not failed. tx rolls
			// back via the defer above (the credit this goroutine made is
			// undone).
			return nil
		}
		return fmt.Errorf("credit deposit: record transaction: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("credit deposit: commit: %w", err)
	}

	return nil
}
