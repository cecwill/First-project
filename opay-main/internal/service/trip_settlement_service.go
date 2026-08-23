package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"

	"github.com/JpEbuka/opay/internal/events"
	"github.com/JpEbuka/opay/internal/model"
	"github.com/JpEbuka/opay/internal/repository"
	"github.com/jackc/pgx/v5"
)

// Narrow interfaces for what TripSettlementService actually needs from each
// collaborator - lets tests supply in-memory fakes instead of a real
// Postgres/NATS connection. *repository.WalletRepository/*repository.
// TransactionRepository/*pgxpool.Pool/*events.Publisher all already satisfy
// these structurally, zero changes needed there.

type walletFinder interface {
	GetByUserID(ctx context.Context, userID string) (*model.Wallet, error)
}

type walletDebiter interface {
	Debit(ctx context.Context, tx pgx.Tx, walletID string, amount float64) (balanceBefore, balanceAfter float64, err error)
}

type transactionRecorder interface {
	Create(ctx context.Context, tx pgx.Tx, transaction *model.Transaction) error
}

type txBeginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

type eventPublisher interface {
	Publish(subject string, payload any) error
}

// TripSettlementService reacts to trip-service's trip.completed event by
// debiting the rider's wallet for the fare, publishing payment.completed
// on success or payment.failed (with no debit taken) if the wallet is
// missing or underfunded - those are legitimate business outcomes, not
// failures of this handler itself. On a successful debit, it also credits
// the driver's earnings wallet (net of platform commission) via
// EarningCreditService - see that type's own doc comment.
type TripSettlementService struct {
	wallets      walletFinder
	debiter      walletDebiter
	transactions transactionRecorder
	db           txBeginner
	publisher    eventPublisher
	earnings     earningCrediter
}

// earningCrediter is the narrow slice of *EarningCreditService this needs -
// same fakeable-interface reasoning as every other collaborator here.
type earningCrediter interface {
	Credit(ctx context.Context, ownerType, earnerUserID, serviceType, reference string, grossAmountCents int64) error
}

func NewTripSettlementService(
	wallets *repository.WalletRepository,
	transactions *repository.TransactionRepository,
	db txBeginner,
	publisher *events.Publisher,
	earnings *EarningCreditService,
) *TripSettlementService {
	return &TripSettlementService{
		wallets:      wallets,
		debiter:      wallets,
		transactions: transactions,
		db:           db,
		publisher:    publisher,
		earnings:     earnings,
	}
}

// Handle decodes a trip.completed payload and settles the fare. Returned
// errors are reserved for infrastructure problems (bad payload, database
// errors unrelated to balance) - wallet-not-found and insufficient-balance
// both publish payment.failed and return nil.
func (s *TripSettlementService) Handle(ctx context.Context, payload []byte) error {
	var evt events.TripCompletedEvent
	if err := json.Unmarshal(payload, &evt); err != nil {
		return fmt.Errorf("trip settlement: decode payload: %w", err)
	}

	wallet, err := s.wallets.GetByUserID(ctx, evt.RiderID)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return s.fail(evt, evt.RiderID, "no wallet on file for rider")
		}
		return fmt.Errorf("trip settlement: look up wallet: %w", err)
	}

	fareAmount := float64(evt.FareCents) / 100

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("trip settlement: begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	balanceBefore, balanceAfter, err := s.debiter.Debit(ctx, tx, wallet.WalletID, fareAmount)
	if err != nil {
		if errors.Is(err, repository.ErrInsufficientBalance) {
			return s.fail(evt, wallet.UserID, "insufficient wallet balance")
		}
		return fmt.Errorf("trip settlement: debit: %w", err)
	}

	txn := &model.Transaction{
		WalletID:         wallet.WalletID,
		Amount:           evt.FareCents,
		Type:             "debit",
		Reference:        "trip:" + evt.ID,
		BalanceBefore:    balanceBefore,
		BalanceAfter:     balanceAfter,
		Status:           "success",
		ServiceType:      "trip",
		ServiceReference: evt.ID,
	}
	if err := s.transactions.Create(ctx, tx, txn); err != nil {
		return fmt.Errorf("trip settlement: record transaction: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("trip settlement: commit: %w", err)
	}

	if err := s.publisher.Publish(events.SubjectPaymentCompleted, events.PaymentCompletedEvent{
		TripID:    evt.ID,
		UserID:    wallet.UserID,
		FareCents: evt.FareCents,
	}); err != nil {
		log.Printf("trip settlement: publish payment.completed: %v", err)
	}

	// Driver earning credit runs in its own transaction, independent of
	// the rider debit already committed above - a failure here must not
	// look like the rider's payment failed (it didn't), so it's logged,
	// not returned. evt.DriverID is empty for a trip that never matched a
	// driver (cancelled before pickup) - nothing to credit in that case.
	if evt.DriverID != "" {
		if err := s.earnings.Credit(ctx, model.OwnerTypeDriver, evt.DriverID, "trip_earning", evt.ID, evt.FareCents); err != nil {
			log.Printf("trip settlement: credit driver earning: %v", err)
		}
	}

	return nil
}

// fail publishes payment.failed for a trip that couldn't be settled - no
// debit has been taken at this point. Publish errors are logged, not
// returned: the settlement decision (fail, don't retry) has already been
// made, and this platform's NATS subscriptions are fire-and-forget, not
// ack/redelivery-based.
func (s *TripSettlementService) fail(evt events.TripCompletedEvent, userID, reason string) error {
	if err := s.publisher.Publish(events.SubjectPaymentFailed, events.PaymentFailedEvent{
		TripID: evt.ID,
		UserID: userID,
		Reason: reason,
	}); err != nil {
		log.Printf("trip settlement: publish payment.failed: %v", err)
	}
	return nil
}
