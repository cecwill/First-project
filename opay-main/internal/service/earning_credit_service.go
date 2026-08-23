package service

import (
	"context"
	"errors"
	"fmt"
	"log"

	"github.com/JpEbuka/opay/internal/events"
	"github.com/JpEbuka/opay/internal/model"
	"github.com/JpEbuka/opay/internal/repository"
	"github.com/jackc/pgx/v5"
)

// walletGetOrCreator is what EarningCreditService needs to reach a
// driver's/restaurant's earnings wallet, creating it JIT if this is their
// first credit - opay has no signup event for "this person is now a
// driver/restaurant" the way it does for customers (see
// WalletRepository.GetOrCreateWalletTx's own doc comment).
type walletGetOrCreator interface {
	GetOrCreateWalletTx(ctx context.Context, tx pgx.Tx, userID, ownerType string) (*model.Wallet, error)
}

type splitApplier interface {
	Apply(ctx context.Context, serviceType, ownerID string, grossAmountCents int64) (SplitResult, error)
}

type commissionLedgerRecorder interface {
	CreateTx(ctx context.Context, tx pgx.Tx, entry *model.CommissionLedgerEntry) error
}

// EarningCreditService credits a driver's or restaurant's earnings wallet
// for a completed trip/order, net of whatever split_rules currently says
// the platform's commission is (see SplitService) - the bookkeeping half
// of this platform's centralized-wallet feature. No real bank payout yet
// (see this platform's wallet/dashboard plan's Phase 3, gated on
// compliance sign-off) - this only moves numbers between wallet rows in
// opay's own database.
type EarningCreditService struct {
	wallets      walletGetOrCreator
	crediter     walletCrediter
	transactions transactionRecorder
	finder       transactionFinder
	ledger       commissionLedgerRecorder
	split        splitApplier
	db           txBeginner
	publisher    eventPublisher
}

func NewEarningCreditService(
	wallets *repository.WalletRepository,
	transactions *repository.TransactionRepository,
	ledger *repository.CommissionLedgerRepository,
	split *SplitService,
	db txBeginner,
	publisher *events.Publisher,
) *EarningCreditService {
	return &EarningCreditService{
		wallets: wallets, crediter: wallets, transactions: transactions,
		finder: transactions, ledger: ledger, split: split, db: db, publisher: publisher,
	}
}

// Credit credits earnerUserID's ownerType (model.OwnerTypeDriver or
// model.OwnerTypeRestaurant) wallet for grossAmountCents earned via
// serviceType/reference (e.g. "trip_earning"/a trip ID), net of the
// currently active split_rules commission. Idempotent on
// "<serviceType>:<reference>:earning" via the same GetByReference
// pre-check + transactions_service_type_service_reference_key race-loser
// pattern every other money-moving path in this repo already uses (see
// OrderPaymentService.Capture) - a redelivered trip.completed/
// order.completed must never double-credit. Returns nil on either a fresh
// credit or an already-processed replay - the caller (TripSettlementService,
// OrderEarningService) can't tell the difference from the return value,
// same as every other idempotent path here.
func (s *EarningCreditService) Credit(
	ctx context.Context,
	ownerType, earnerUserID, serviceType, reference string,
	grossAmountCents int64,
) error {
	txnReference := serviceType + ":" + reference + ":earning"

	if _, err := s.finder.GetByReference(ctx, txnReference); err == nil {
		return nil
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("earning credit: check existing: %w", err)
	}

	split, err := s.split.Apply(ctx, serviceType, earnerUserID, grossAmountCents)
	if err != nil {
		return fmt.Errorf("earning credit: apply split: %w", err)
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("earning credit: begin tx: %w", err)
	}
	defer tx.Rollback(ctx)

	wallet, err := s.wallets.GetOrCreateWalletTx(ctx, tx, earnerUserID, ownerType)
	if err != nil {
		return fmt.Errorf("earning credit: get or create wallet: %w", err)
	}

	netAmount := float64(split.NetToEarnerCents) / 100
	balanceBefore, balanceAfter, err := s.crediter.Credit(ctx, tx, wallet.WalletID, netAmount)
	if err != nil {
		return fmt.Errorf("earning credit: credit wallet: %w", err)
	}

	txn := &model.Transaction{
		WalletID:         wallet.WalletID,
		Amount:           split.NetToEarnerCents,
		Type:             "credit",
		Reference:        txnReference,
		BalanceBefore:    balanceBefore,
		BalanceAfter:     balanceAfter,
		Status:           "success",
		ServiceType:      serviceType,
		ServiceReference: reference,
	}
	if err := s.transactions.Create(ctx, tx, txn); err != nil {
		if isUniqueViolation(err) {
			// Lost a race to a concurrent delivery of the same event - the
			// winner already credited this, not a real failure.
			return nil
		}
		return fmt.Errorf("earning credit: record transaction: %w", err)
	}

	// Move the platform's own cut into the PLATFORM sentinel wallet too -
	// commission_ledger below only ever recorded what the platform was
	// owed, never actually moved it anywhere, so its balance permanently
	// diverged from the ledger's running total. Skipped entirely when
	// there's nothing to move (the default 0-basis-point split, before a
	// human configures a real commission - see SplitService): a zero-
	// amount credit would be a no-op balance change and pure transaction-
	// history noise. No unique-violation handling needed here the way the
	// earner's own insert above needs it - a concurrent delivery of the
	// same event already lost its race and returned nil at that insert,
	// above, so nothing else can reach this line for the same event.
	if split.PlatformCutCents > 0 {
		platformWallet, err := s.wallets.GetOrCreateWalletTx(ctx, tx, model.PlatformSentinelUserID, model.OwnerTypePlatform)
		if err != nil {
			return fmt.Errorf("earning credit: get or create platform wallet: %w", err)
		}

		platformAmount := float64(split.PlatformCutCents) / 100
		platformBalanceBefore, platformBalanceAfter, err := s.crediter.Credit(ctx, tx, platformWallet.WalletID, platformAmount)
		if err != nil {
			return fmt.Errorf("earning credit: credit platform wallet: %w", err)
		}

		if err := s.transactions.Create(ctx, tx, &model.Transaction{
			WalletID:         platformWallet.WalletID,
			Amount:           split.PlatformCutCents,
			Type:             "credit",
			Reference:        txnReference + ":platform_commission",
			BalanceBefore:    platformBalanceBefore,
			BalanceAfter:     platformBalanceAfter,
			Status:           "success",
			ServiceType:      serviceType,
			ServiceReference: reference + ":platform_commission",
		}); err != nil {
			return fmt.Errorf("earning credit: record platform transaction: %w", err)
		}
	}

	if err := s.ledger.CreateTx(ctx, tx, &model.CommissionLedgerEntry{
		TransactionID:         txn.TransactionID,
		SplitRuleID:           split.SplitRuleID,
		GrossAmountCents:      grossAmountCents,
		CommissionAmountCents: split.PlatformCutCents,
		NetAmountCents:        split.NetToEarnerCents,
		OwnerType:             ownerType,
		ServiceType:           serviceType,
	}); err != nil {
		return fmt.Errorf("earning credit: record ledger entry: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("earning credit: commit: %w", err)
	}

	subject := events.SubjectDriverEarningCredited
	if ownerType == model.OwnerTypeRestaurant {
		subject = events.SubjectRestaurantEarningCredited
	}
	if err := s.publisher.Publish(subject, events.EarningCreditedEvent{
		UserID:           earnerUserID,
		OwnerType:        ownerType,
		ServiceType:      serviceType,
		ServiceReference: reference,
		NetAmountCents:   split.NetToEarnerCents,
	}); err != nil {
		log.Printf("publish %s: %v", subject, err)
	}

	return nil
}
