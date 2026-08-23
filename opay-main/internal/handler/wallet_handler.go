package handler

import (
	"encoding/json"
	"log"
	"net/http"

	"github.com/JpEbuka/opay/internal/service"
	"github.com/JpEbuka/opay/internal/utils"
)

type WalletHandler struct {
	service *service.WalletService
}

func NewWalletHandler(service *service.WalletService) *WalletHandler {
	return &WalletHandler{service: service}
}

func (h *WalletHandler) CreateWallet(w http.ResponseWriter, r *http.Request) {
	log.Println("Handler reached")

	var req CreateWalletRequest

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		log.Println("Decode error:", err)
		utils.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	log.Println("Decoded userID:", req.UserID)

	wallet, err := h.service.CreateWallet(r.Context(), req.UserID)
	if err != nil {
		log.Println("Service error:", err)
		utils.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	log.Println("Wallet created:", wallet)

	utils.Success(w, http.StatusCreated, "Wallet created successfully", wallet)
}

func (h *WalletHandler) GetWalletByUserID(
	w http.ResponseWriter,
	r *http.Request,
) {
	userID := r.PathValue("user_id")

	wallet, err := h.service.GetWalletByUserID(r.Context(), userID)
	if err != nil {
		utils.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	utils.Success(w, http.StatusAccepted, "Wallet fetched successfully", wallet)
}

func (h *WalletHandler) GetWalletByWalletID(
	w http.ResponseWriter,
	r *http.Request,
) {
	walletID := r.PathValue("wallet_id")

	wallet, err := h.service.GetWalletByWalletID(r.Context(), walletID)
	if err != nil {
		utils.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	utils.Success(w, http.StatusAccepted, "Wallet fetched successfully", wallet)
}

func (h *WalletHandler) GetWalletBalance(
	w http.ResponseWriter,
	r *http.Request,
) {
	userID := r.PathValue("user_id")

	balance, err := h.service.GetWalletBalance(
		r.Context(),
		userID,
	)
	if err != nil {
		utils.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	utils.Success(
		w,
		http.StatusOK,
		"Balance fetched successfully",
		map[string]any{
			"balance": balance,
		},
	)
}
