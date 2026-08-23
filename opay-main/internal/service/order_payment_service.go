package service

import (
	"context"
	"errors"
	"fmt"

	"github.com/JpEbuka/opay/internal/model"
	"github.com/JpEbuka/opay/internal/repository"
	"github.com/jackc/pgx/v5"
)

// transactionFinder is the narrow slice of *repository.TransactionRepository
// OrderPaymentService needs for idempotency lookups.
type transactionFinder interface {
	GetByReference(ctx context.Context, reference string) (*model.Transaction, error)
}

// CaptureStatus mirrors proto/payment/v1's CaptureStatus enum by name only -
// this package doesn't import the generated proto types, same cross-repo
// boundary discipline as everything else in this platform (the gRPC
// transport layer, not the domain layer, is where proto types belong).
type CaptureStatus int

const (
	CaptureStatusCaptured CaptureStatus = iota
	CaptureStatusInsufficientBalance
	CaptureStatusWalletNotFound
)

// CaptureResult is what OrderPaymentService.Capture returns on any outcome
// that isn't an infrastructure error - insufficient balance and no wallet
// on file are legitimate business outcomes, not failures of this handler.
type CaptureResult struct {
	TransactionID     string
	Status            CaptureStatus
	BalanceAfterCents int64
}

// OrderPaymentService synchronously debits a user's wallet for an order,
// for services (chowdeck) that need an immediate yes/no answer rather than
// reacting to a NATS event later - structurally the same shape as
// TripSettlementService (same narrow collaborator interfaces, same atomic
// Debit-within-a-tx flow), but synchronous: it returns the outcome to the
// caller instead of publishing payment.completed/payment.failed, since
// those subjects are already a {trip_id, ...} contract notification-service
// and trip-service parse - reusing them here for order payments would be a
// silent breaking change to that contract, not an extension of it.
type OrderPaymentService struct {
	wallets      walletFinder
	debiter      walletDebiter
	transactions transactionRecorder
	finder       transactionFinder
	db           txBeginner
}

func NewOrderPaymentService(
	wallets *repository.WalletRepository,
	transactions *repository.TransactionRepository,
	db txBeginner,
) *OrderPaymentService {
	return &OrderPaymentService{
		wallets:      wallets,
		debiter:      wallets,
		transactions: transactions,
		finder:       transactions,
		db:           db,
	}
}

// Capture debits userID's wallet amountCents for orderID. Calling it again
// with the same orderID after a successful capture returns the original
// transaction rather than debiting twice - orderID (via the "order:"+orderID
// reference convention, mirroring TripSettlementService's "trip:"+evt.ID) is
// the idempotency key, not a separate request ID, since the caller (chowdeck)
// has exactly one order to pay for and no other natural retry key.
func (s *OrderPaymentService) Capture(
	ctx context.Context,
	userID, orderID string,
	amountCents int64,
) (*CaptureResult, error) {
	txnReference := "order:" + orderID

	if existing, err := s.finder.GetByReference(ctx, txnReference); err == nil {
		return &CaptureResult{
			TransactionID:     existing.TransactionID,
			Status:            CaptureStatusCaptured,
			BalanceAfterCents: int64(existing.BalanceAfter * 100),
		}, nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("order payment: check existing capture: %w", err)
	}

	wallet, err := s.wallets.GetByUserID(ctx, userID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return &CaptureResult{Status: CaptureStatusWalletNotFound}, nil
		}
		return nil, fmt.Errorf("order payment: look up wallet: %w", err)
	}

	amount := float64(amountCents) / 100

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("order payment: begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	_, balanceAfter, err := s.debiter.Debit(ctx, tx, wallet.WalletID, amount)
	if err != nil {
		if errors.Is(err, repository.ErrInsufficientBalance) {
			return &CaptureResult{Status: CaptureStatusInsufficientBalance}, nil
		}
		return nil, fmt.Errorf("order payment: debit: %w", err)
	}

	txn := &model.Transaction{
		WalletID:         wallet.WalletID,
		Amount:           amountCents,
		Type:             "debit",
		Reference:        txnReference,
		BalanceBefore:    balanceAfter + amount,
		BalanceAfter:     balanceAfter,
		Status:           "success",
		ServiceType:      "order",
		ServiceReference: orderID,
	}
	if err := s.transactions.Create(ctx, tx, txn); err != nil {
		return nil, fmt.Errorf("order payment: record transaction: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("order payment: commit: %w", err)
	}

	return &CaptureResult{
		TransactionID:     txn.TransactionID,
		Status:            CaptureStatusCaptured,
		BalanceAfterCents: int64(balanceAfter * 100),
	}, nil
}
