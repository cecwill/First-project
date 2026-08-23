// Package grpc adapts service.OrderPaymentService to the generated
// PaymentService gRPC contract defined in proto/payment/v1/payment.proto.
package grpc

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/JpEbuka/opay/internal/service"
	paymentv1 "github.com/JpEbuka/opay/proto/payment/v1"
)

// paymentCapturer is the narrow slice of *service.OrderPaymentService this
// transport needs. OrderPaymentService's own constructor takes concrete
// Postgres-backed repository types (unfakeable without a real DB, same as
// TripSettlementService), so - unlike trip-service's transport, which takes
// trip.Service's concrete type directly because trip.Service is itself
// already built on an exported/fakeable repository interface - this layer
// defines its own small interface at the transport/domain boundary so it
// can be tested without a database.
type paymentCapturer interface {
	Capture(ctx context.Context, userID, orderID string, amountCents int64) (*service.CaptureResult, error)
}

type Server struct {
	paymentv1.UnimplementedPaymentServiceServer

	payments paymentCapturer
}

func NewServer(payments paymentCapturer) *Server {
	return &Server{payments: payments}
}

func (s *Server) CapturePayment(ctx context.Context, req *paymentv1.CapturePaymentRequest) (*paymentv1.CapturePaymentResponse, error) {
	if req.GetUserId() == "" {
		return nil, status.Error(codes.InvalidArgument, "user_id is required")
	}
	if req.GetOrderId() == "" {
		return nil, status.Error(codes.InvalidArgument, "order_id is required")
	}
	if req.GetAmountCents() <= 0 {
		return nil, status.Error(codes.InvalidArgument, "amount_cents must be positive")
	}

	result, err := s.payments.Capture(ctx, req.GetUserId(), req.GetOrderId(), req.GetAmountCents())
	if err != nil {
		return nil, status.Errorf(codes.Internal, "capture payment: %v", err)
	}

	return &paymentv1.CapturePaymentResponse{
		TransactionId:     result.TransactionID,
		Status:            captureStatusToProto[result.Status],
		BalanceAfterCents: result.BalanceAfterCents,
	}, nil
}

var captureStatusToProto = map[service.CaptureStatus]paymentv1.CaptureStatus{
	service.CaptureStatusCaptured:            paymentv1.CaptureStatus_CAPTURE_STATUS_CAPTURED,
	service.CaptureStatusInsufficientBalance: paymentv1.CaptureStatus_CAPTURE_STATUS_INSUFFICIENT_BALANCE,
	service.CaptureStatusWalletNotFound:      paymentv1.CaptureStatus_CAPTURE_STATUS_WALLET_NOT_FOUND,
}
