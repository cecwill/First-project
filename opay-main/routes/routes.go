package routes

import (
	"net/http"

	"github.com/JpEbuka/opay/internal/handler"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

func SetupRoutes(
	healthHandler *handler.HealthHandler,
	readyHandler *handler.ReadyHandler,
	walletHandler *handler.WalletHandler,
	virtualAccountHandler *handler.VirtualAccountHandler,
	monnifyWebhookHandler *handler.WebhookHandler,
	paystackWebhookHandler *handler.WebhookHandler,
	adminHandler *handler.AdminHandler,
) *http.ServeMux {

	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", healthHandler.Health)
	mux.HandleFunc("GET /ready", readyHandler.Ready)
	mux.Handle("GET /metrics", promhttp.Handler())
	// No POST /auth/register - authentication is the sole signup path.
	// opay provisions its own user/wallet/virtual-account rows off
	// authentication's user.registered NATS event instead (see
	// internal/service/user_service.go's ProvisionCustomer/Handle).

	// Wallet.
	mux.HandleFunc("POST /wallet", walletHandler.CreateWallet)
	mux.HandleFunc("GET /wallet/user/{user_id}", walletHandler.GetWalletByUserID)
	mux.HandleFunc("GET /wallet/{wallet_id}", walletHandler.GetWalletByWalletID)
	mux.HandleFunc("GET /wallet/balance/{user_id}", walletHandler.GetWalletBalance)
	mux.HandleFunc("GET /wallet/accounts/{user_id}", virtualAccountHandler.ListVirtualAccounts)

	// Deposit notifications - reserved/dedicated-account funding. One
	// route per provider (each signs and shapes its webhooks
	// differently), both handled by the same generic handler.WebhookHandler
	// (see its own doc comment) and crediting through the same shared,
	// idempotent WebhookService.CreditDeposit.
	mux.HandleFunc("POST /webhooks/monnify", monnifyWebhookHandler.HandleWebhook)
	mux.HandleFunc("POST /webhooks/paystack", paystackWebhookHandler.HandleWebhook)

	// Admin listing - see handler.AdminHandler's own doc comment for why
	// these aren't permission-gated yet.
	mux.HandleFunc("GET /admin/wallets", adminHandler.ListWallets)
	mux.HandleFunc("GET /admin/transactions", adminHandler.ListTransactions)
	mux.HandleFunc("POST /admin/split-rules", adminHandler.CreateSplitRule)
	mux.HandleFunc("GET /admin/split-rules", adminHandler.ListSplitRules)
	mux.HandleFunc("PUT /admin/split-rules/{id}/deactivate", adminHandler.DeactivateSplitRule)

	return mux
}
