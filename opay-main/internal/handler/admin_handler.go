package handler

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"

	"github.com/JpEbuka/opay/internal/service"
	"github.com/JpEbuka/opay/internal/utils"
)

const (
	defaultListLimit = 50
	maxListLimit     = 200
)

// AdminHandler exposes read-only listing endpoints for admin-service (a
// forthcoming separate repo) to aggregate - see
// internal/service.AdminService's own doc comment. NOT permission-gated:
// these are reachable by anyone who can reach opay's HTTP port today.
// That's acceptable only because opay is a ClusterIP-only, in-cluster
// service with no external ingress yet (see cluster-infra's README) - this
// must be closed before admin-service goes live, by putting authentication's
// RBAC in front of it (see this platform's wallet/dashboard plan, Phase 2).
type AdminHandler struct {
	service *service.AdminService
}

func NewAdminHandler(service *service.AdminService) *AdminHandler {
	return &AdminHandler{service: service}
}

func (h *AdminHandler) ListWallets(w http.ResponseWriter, r *http.Request) {
	limit, offset := paginationParams(r)
	ownerType := r.URL.Query().Get("owner_type")

	wallets, err := h.service.ListWallets(r.Context(), ownerType, limit, offset)
	if err != nil {
		utils.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	utils.Success(w, http.StatusOK, "wallets fetched successfully", wallets)
}

func (h *AdminHandler) ListTransactions(w http.ResponseWriter, r *http.Request) {
	limit, offset := paginationParams(r)
	serviceType := r.URL.Query().Get("service_type")

	transactions, err := h.service.ListTransactions(r.Context(), serviceType, limit, offset)
	if err != nil {
		utils.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	utils.Success(w, http.StatusOK, "transactions fetched successfully", transactions)
}

func (h *AdminHandler) CreateSplitRule(w http.ResponseWriter, r *http.Request) {
	var req CreateSplitRuleRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		utils.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	rule, err := h.service.CreateSplitRule(r.Context(), req.ServiceType, req.OwnerID, req.CreatedBy, req.PlatformCommissionBP)
	if err != nil {
		if errors.Is(err, service.ErrInvalidCommission) {
			utils.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		utils.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	utils.Success(w, http.StatusCreated, "split rule created successfully", rule)
}

func (h *AdminHandler) ListSplitRules(w http.ResponseWriter, r *http.Request) {
	limit, offset := paginationParams(r)
	serviceType := r.URL.Query().Get("service_type")

	rules, err := h.service.ListSplitRules(r.Context(), serviceType, limit, offset)
	if err != nil {
		utils.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	utils.Success(w, http.StatusOK, "split rules fetched successfully", rules)
}

func (h *AdminHandler) DeactivateSplitRule(w http.ResponseWriter, r *http.Request) {
	splitRuleID := r.PathValue("id")

	if err := h.service.DeactivateSplitRule(r.Context(), splitRuleID); err != nil {
		utils.Error(w, err.Error(), http.StatusNotFound)
		return
	}

	utils.Success(w, http.StatusOK, "split rule deactivated successfully", nil)
}

// paginationParams reads ?limit=&offset= off the query string, clamping
// limit to (0, maxListLimit] and defaulting an unset/invalid value to
// defaultListLimit - never trusts the caller for an unbounded query.
func paginationParams(r *http.Request) (limit, offset int) {
	limit = defaultListLimit
	if v, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && v > 0 && v <= maxListLimit {
		limit = v
	}

	offset = 0
	if v, err := strconv.Atoi(r.URL.Query().Get("offset")); err == nil && v >= 0 {
		offset = v
	}

	return limit, offset
}
