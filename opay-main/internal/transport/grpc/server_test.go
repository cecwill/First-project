package grpc

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	"github.com/JpEbuka/opay/internal/auth"
	"github.com/JpEbuka/opay/internal/service"
	paymentv1 "github.com/JpEbuka/opay/proto/payment/v1"
)

// fakeCapturer is a minimal stand-in for *service.OrderPaymentService - its
// own dependencies are concrete Postgres repositories with no fakeable
// interface, so testing this transport layer goes through this instead.
type fakeCapturer struct {
	result   *service.CaptureResult
	err      error
	gotUser  string
	gotOrder string
	gotCents int64
}

func (f *fakeCapturer) Capture(ctx context.Context, userID, orderID string, amountCents int64) (*service.CaptureResult, error) {
	f.gotUser, f.gotOrder, f.gotCents = userID, orderID, amountCents
	if f.err != nil {
		return nil, f.err
	}
	return f.result, nil
}

func dialTestServer(t *testing.T, capturer *fakeCapturer, publicKey *rsa.PublicKey) *grpc.ClientConn {
	t.Helper()

	lis := bufconn.Listen(1024 * 1024)
	grpcServer := grpc.NewServer(grpc.UnaryInterceptor(auth.UnaryInterceptor(publicKey)))
	paymentv1.RegisterPaymentServiceServer(grpcServer, NewServer(capturer))

	go func() {
		_ = grpcServer.Serve(lis)
	}()
	t.Cleanup(grpcServer.Stop)

	conn, err := grpc.NewClient(
		"passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return lis.DialContext(ctx)
		}),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("dial bufconn: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })

	return conn
}

func metadataCtxWithBearer(token string) context.Context {
	return metadata.NewOutgoingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+token))
}

func signedToken(t *testing.T, key *rsa.PrivateKey) string {
	t.Helper()
	claims := auth.Claims{
		UserID: "service-account-1",
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(time.Hour)),
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(key)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return token
}

func TestServer_CapturePayment_AuthenticatedCallSucceeds(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	capturer := &fakeCapturer{result: &service.CaptureResult{
		TransactionID: "txn-1", Status: service.CaptureStatusCaptured, BalanceAfterCents: 350000,
	}}
	conn := dialTestServer(t, capturer, &key.PublicKey)
	client := paymentv1.NewPaymentServiceClient(conn)

	ctx := metadataCtxWithBearer(signedToken(t, key))
	resp, err := client.CapturePayment(ctx, &paymentv1.CapturePaymentRequest{
		UserId: "user-1", OrderId: "order-1", AmountCents: 150000,
	})
	if err != nil {
		t.Fatalf("CapturePayment: %v", err)
	}

	if resp.TransactionId != "txn-1" {
		t.Errorf("TransactionId = %q, want txn-1", resp.TransactionId)
	}
	if resp.Status != paymentv1.CaptureStatus_CAPTURE_STATUS_CAPTURED {
		t.Errorf("Status = %v, want CAPTURED", resp.Status)
	}
	if capturer.gotUser != "user-1" || capturer.gotOrder != "order-1" || capturer.gotCents != 150000 {
		t.Errorf("Capture called with (%q, %q, %d), want (user-1, order-1, 150000)", capturer.gotUser, capturer.gotOrder, capturer.gotCents)
	}
}

func TestServer_CapturePayment_UnauthenticatedCallRejected(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	capturer := &fakeCapturer{result: &service.CaptureResult{Status: service.CaptureStatusCaptured}}
	conn := dialTestServer(t, capturer, &key.PublicKey)
	client := paymentv1.NewPaymentServiceClient(conn)

	_, err = client.CapturePayment(context.Background(), &paymentv1.CapturePaymentRequest{
		UserId: "user-1", OrderId: "order-1", AmountCents: 150000,
	})
	if err == nil {
		t.Fatal("CapturePayment error = nil, want Unauthenticated for a call with no token")
	}
	if status.Code(err) != codes.Unauthenticated {
		t.Errorf("code = %v, want Unauthenticated", status.Code(err))
	}
	if capturer.gotOrder != "" {
		t.Error("Capture should never have been called for an unauthenticated request")
	}
}

func TestServer_CapturePayment_ValidatesRequiredFields(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	capturer := &fakeCapturer{result: &service.CaptureResult{Status: service.CaptureStatusCaptured}}
	conn := dialTestServer(t, capturer, &key.PublicKey)
	client := paymentv1.NewPaymentServiceClient(conn)
	ctx := metadataCtxWithBearer(signedToken(t, key))

	_, err = client.CapturePayment(ctx, &paymentv1.CapturePaymentRequest{
		UserId: "user-1", OrderId: "", AmountCents: 150000,
	})
	if status.Code(err) != codes.InvalidArgument {
		t.Errorf("code = %v, want InvalidArgument for a missing order_id", status.Code(err))
	}
}

func TestServer_CapturePayment_DomainErrorMapsToInternal(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}

	capturer := &fakeCapturer{err: errors.New("db unavailable")}
	conn := dialTestServer(t, capturer, &key.PublicKey)
	client := paymentv1.NewPaymentServiceClient(conn)
	ctx := metadataCtxWithBearer(signedToken(t, key))

	_, err = client.CapturePayment(ctx, &paymentv1.CapturePaymentRequest{
		UserId: "user-1", OrderId: "order-1", AmountCents: 150000,
	})
	if status.Code(err) != codes.Internal {
		t.Errorf("code = %v, want Internal for an infrastructure error", status.Code(err))
	}
}
