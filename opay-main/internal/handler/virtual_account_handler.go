package handler

import (
	"context"
	"net/http"

	"github.com/JpEbuka/opay/internal/model"
	"github.com/JpEbuka/opay/internal/utils"
)

// virtualAccountLister is the one method VirtualAccountHandler needs from
// VirtualAccountService - narrowed so tests can fake it.
type virtualAccountLister interface {
	ListByUserID(ctx context.Context, userID string) ([]*model.VirtualAccount, error)
}

type VirtualAccountHandler struct {
	service virtualAccountLister
}

func NewVirtualAccountHandler(service virtualAccountLister) *VirtualAccountHandler {
	return &VirtualAccountHandler{service: service}
}

// ListVirtualAccounts returns every deposit account (one per registered
// payment provider) userID has - re-fetchable after registration, e.g. if
// the depositor closed the signup confirmation screen before funding
// either account.
func (h *VirtualAccountHandler) ListVirtualAccounts(w http.ResponseWriter, r *http.Request) {
	userID := r.PathValue("user_id")

	accounts, err := h.service.ListByUserID(r.Context(), userID)
	if err != nil {
		utils.Error(w, "failed to fetch virtual accounts", http.StatusInternalServerError)
		return
	}

	utils.Success(w, http.StatusOK, "Virtual accounts fetched successfully", accounts)
}
