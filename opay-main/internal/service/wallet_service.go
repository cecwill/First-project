package service

import (
	"context"
	"errors"

	"github.com/JpEbuka/opay/internal/model"
	"github.com/JpEbuka/opay/internal/repository"
)

type WalletService struct {
	repo *repository.WalletRepository
}

func NewWalletService(repo *repository.WalletRepository) *WalletService {
	return &WalletService{repo: repo}
}

func (s *WalletService) CreateWallet(ctx context.Context, user_id string) (*model.Wallet, error) {

	createdWallet, err := s.repo.CreateWallet(ctx, user_id)
	if err != nil {
		return nil, err
	}

	return createdWallet, nil
}

func (s *WalletService) GetWalletByUserID(
	ctx context.Context,
	userID string,
) (*model.Wallet, error) {

	if userID == "" {
		return nil, errors.New("user ID is required")
	}

	wallet, err := s.repo.GetByUserID(ctx, userID)
	if err != nil {
		return nil, err
	}

	return wallet, nil
}

func (s *WalletService) GetWalletByWalletID(
	ctx context.Context,
	walletID string,
) (*model.Wallet, error) {

	if walletID == "" {
		return nil, errors.New("wallet ID is required")
	}

	wallet, err := s.repo.GetByWalletID(ctx, walletID)
	if err != nil {
		return nil, err
	}

	return wallet, nil
}

func (s *WalletService) GetWalletBalance(
	ctx context.Context,
	userID string,
) (float64, error) {
	wallet, err := s.repo.GetByUserID(ctx, userID)
	if err != nil {
		return 0, err
	}
	return wallet.Balance, nil
}
