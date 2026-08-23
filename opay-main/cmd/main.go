package main

import (
	"context"
	"errors"
	"log"
	"net"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"

	"github.com/JpEbuka/opay/config"
	"github.com/JpEbuka/opay/internal/auth"
	"github.com/JpEbuka/opay/internal/client/monnify"
	"github.com/JpEbuka/opay/internal/client/paystack"
	"github.com/JpEbuka/opay/internal/database"
	"github.com/JpEbuka/opay/internal/events"
	"github.com/JpEbuka/opay/internal/handler"
	"github.com/JpEbuka/opay/internal/metrics"
	"github.com/JpEbuka/opay/internal/provider"
	"github.com/JpEbuka/opay/internal/repository"
	"github.com/JpEbuka/opay/internal/service"
	grpctransport "github.com/JpEbuka/opay/internal/transport/grpc"
	paymentv1 "github.com/JpEbuka/opay/proto/payment/v1"
	"github.com/JpEbuka/opay/routes"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()

	log.Println("Loading config...")
	cfg, err := config.Load()
	if err != nil {
		log.Fatalf("load config: %v", err)
	}

	log.Println("Connecting to database...")
	db := database.Connect(cfg)
	defer db.Close()

	log.Println("Database connected.")

	monnifyClient := monnify.NewMonnifyClient(
		cfg.MONNIFY_API_KEY,
		cfg.MONNIFY_SECRET_KEY,
		cfg.MONNIFY_CONTRACT_CODE,
		cfg.MONNIFY_BASE_URL,
	)
	paystackClient := paystack.NewClient(cfg.PAYSTACK_SECRET_KEY, cfg.PAYSTACK_BASE_URL)

	monnifyProvider := monnify.NewAdapter(monnifyClient)
	paystackProvider := paystack.NewAdapter(paystackClient, cfg.PAYSTACK_PREFERRED_BANK)
	// Every service below (VirtualAccountService, WebhookService via its
	// per-provider handlers, ReconciliationService) is written against
	// provider.Provider, never a specific provider's client - adding a
	// third payment processor later only means adding its adapter to this
	// slice, never touching business logic.
	providers := []provider.Provider{monnifyProvider, paystackProvider}

	log.Println("Creating handlers...")

	healthHandler := handler.NewHealthHandler()
	readyHandler := handler.NewReadyHandler(db)

	userRepo := repository.NewUserRepository(db)
	walletRepo := repository.NewWalletRepository(db)
	virtualAccountRepo := repository.NewVirtualAccountRepository(db)
	transactionRepo := repository.NewTransactionRepository(db)

	virtualAccountService := service.NewVirtualAccountService(virtualAccountRepo, providers)
	userService := service.NewUserService(userRepo, walletRepo, virtualAccountService, db)
	walletService := service.NewWalletService(walletRepo)
	webhookService := service.NewWebhookService(transactionRepo, walletRepo, virtualAccountRepo, db)

	walletHandler := handler.NewWalletHandler(walletService)
	virtualAccountHandler := handler.NewVirtualAccountHandler(virtualAccountService)
	monnifyWebhookHandler := handler.NewWebhookHandler(webhookService, monnifyProvider)
	paystackWebhookHandler := handler.NewWebhookHandler(webhookService, paystackProvider)

	log.Println("Connecting to NATS...")
	publisher, err := events.Connect(cfg.NATSURL)
	if err != nil {
		log.Fatalf("connect to NATS: %v", err)
	}
	defer publisher.Close()

	orderPaymentSvc := service.NewOrderPaymentService(walletRepo, transactionRepo, db)

	splitRuleRepo := repository.NewSplitRuleRepository(db)
	commissionLedgerRepo := repository.NewCommissionLedgerRepository(db)
	splitService := service.NewSplitService(splitRuleRepo)
	earningCreditService := service.NewEarningCreditService(walletRepo, transactionRepo, commissionLedgerRepo, splitService, db, publisher)

	adminService := service.NewAdminService(walletRepo, transactionRepo, splitRuleRepo)
	adminHandler := handler.NewAdminHandler(adminService)

	log.Println("Fetching authentication's public key...")
	authPublicKey, err := auth.FetchPublicKey(context.Background(), cfg.AuthPublicKeyURL)
	if err != nil {
		log.Fatalf("fetch auth public key: %v", err)
	}

	grpcServer := grpc.NewServer(grpc.UnaryInterceptor(auth.UnaryInterceptor(authPublicKey)))
	paymentv1.RegisterPaymentServiceServer(grpcServer, grpctransport.NewServer(orderPaymentSvc))

	grpcLis, err := net.Listen("tcp", ":"+cfg.GRPCPort)
	if err != nil {
		log.Fatalf("listen on gRPC port %s: %v", cfg.GRPCPort, err)
	}

	go func() {
		log.Printf("opay gRPC server listening on :%s", cfg.GRPCPort)
		if err := grpcServer.Serve(grpcLis); err != nil {
			log.Printf("gRPC server stopped: %v", err)
		}
	}()
	defer grpcServer.GracefulStop()

	settlementSvc := service.NewTripSettlementService(walletRepo, transactionRepo, db, publisher, earningCreditService)
	// QueueSubscribe, not Subscribe: with an HPA already defined for this
	// service (deploy/k8s/hpa.yaml), a plain Subscribe would fan every
	// trip.completed event out to every replica instead of load-balancing
	// across them - see events.Publisher.QueueSubscribe's own doc comment.
	const tripCompletedQueueGroup = "opay-trip-settlement"
	tripCompletedSub, err := publisher.QueueSubscribe(events.SubjectTripCompleted, tripCompletedQueueGroup, func(data []byte) {
		if err := settlementSvc.Handle(context.Background(), data); err != nil {
			log.Printf("trip.completed: %v", err)
		}
	})
	if err != nil {
		log.Fatalf("subscribe to trip.completed: %v", err)
	}
	defer func() {
		if err := tripCompletedSub.Unsubscribe(); err != nil {
			log.Printf("unsubscribe trip.completed: %v", err)
		}
	}()

	// QueueSubscribe, not Subscribe: same HPA-fan-out reasoning as
	// trip.completed above - each replica joining the same queue group
	// means exactly one of them provisions a given user, not all of them
	// redundantly racing to do it.
	const userRegisteredQueueGroup = "opay-user-provisioning"
	userRegisteredSub, err := publisher.QueueSubscribe(events.SubjectUserRegistered, userRegisteredQueueGroup, func(data []byte) {
		if err := userService.Handle(context.Background(), data); err != nil {
			log.Printf("user.registered: %v", err)
		}
	})
	if err != nil {
		log.Fatalf("subscribe to user.registered: %v", err)
	}
	defer func() {
		if err := userRegisteredSub.Unsubscribe(); err != nil {
			log.Printf("unsubscribe user.registered: %v", err)
		}
	}()

	orderEarningSvc := service.NewOrderEarningService(earningCreditService)
	// QueueSubscribe, not Subscribe: same HPA-fan-out reasoning as
	// trip.completed above.
	const orderCompletedQueueGroup = "opay-order-earning"
	orderCompletedSub, err := publisher.QueueSubscribe(events.SubjectOrderCompleted, orderCompletedQueueGroup, func(data []byte) {
		if err := orderEarningSvc.Handle(context.Background(), data); err != nil {
			log.Printf("order.completed: %v", err)
		}
	})
	if err != nil {
		log.Fatalf("subscribe to order.completed: %v", err)
	}
	defer func() {
		if err := orderCompletedSub.Unsubscribe(); err != nil {
			log.Printf("unsubscribe order.completed: %v", err)
		}
	}()

	// Catches a deposit webhook that never arrived - see
	// ReconciliationService's own doc comment. 15 minutes: frequent enough
	// that a missed webhook doesn't leave a wallet under-credited for long,
	// infrequent enough to stay a cheap, occasional call to Monnify's
	// search API rather than hammering it.
	const reconciliationInterval = 15 * time.Minute
	reconciliationSvc := service.NewReconciliationService(webhookService, providers, userRepo)
	go reconciliationSvc.RunPeriodically(ctx, reconciliationInterval)

	log.Println("Setting up routes...")

	router := routes.SetupRoutes(
		healthHandler,
		readyHandler,
		walletHandler,
		virtualAccountHandler,
		monnifyWebhookHandler,
		paystackWebhookHandler,
		adminHandler,
	)

	server := &http.Server{
		Addr:    ":" + cfg.Port,
		Handler: metrics.Middleware(router),
	}

	// Runs the HTTP server in its own goroutine so this function can select
	// on ctx.Done() (SIGTERM/SIGINT) below and drain in-flight requests via
	// Shutdown instead of the process being hard-killed mid-request on
	// every rolling deploy - previously ListenAndServe blocked forever
	// here, so none of this file's deferred cleanup (grpcServer.
	// GracefulStop, publisher.Close, tripCompletedSub.Unsubscribe, db.
	// Close) ever ran on a real shutdown signal, only on a crash.
	serveErr := make(chan error, 1)
	go func() {
		log.Printf("Payment Service running on port %s", cfg.Port)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serveErr <- err
			return
		}
		serveErr <- nil
	}()

	select {
	case err := <-serveErr:
		if err != nil {
			log.Fatal(err)
		}
	case <-ctx.Done():
		log.Println("shutting down: draining in-flight requests")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("http server shutdown: %v", err)
		}
	}
}
