package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

func generateKeyPair(t *testing.T) (*rsa.PrivateKey, *rsa.PublicKey) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate key: %v", err)
	}
	return key, &key.PublicKey
}

func signToken(t *testing.T, key *rsa.PrivateKey, userID string, expiry time.Time) string {
	t.Helper()
	claims := Claims{
		UserID: userID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(expiry),
		},
	}
	token, err := jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(key)
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return token
}

func callWithAuthHeader(t *testing.T, interceptor grpc.UnaryServerInterceptor, header string) (any, error) {
	t.Helper()

	ctx := context.Background()
	if header != "" {
		ctx = metadata.NewIncomingContext(ctx, metadata.Pairs("authorization", header))
	}

	var gotCtx context.Context
	handler := func(ctx context.Context, req any) (any, error) {
		gotCtx = ctx
		return "ok", nil
	}

	resp, err := interceptor(ctx, "req", &grpc.UnaryServerInfo{FullMethod: "/trip.v1.TripService/RequestTrip"}, handler)
	if err == nil && gotCtx != nil {
		if uid, ok := UserIDFromContext(gotCtx); ok {
			t.Logf("authenticated as user_id=%s", uid)
		}
	}
	return resp, err
}

func TestUnaryInterceptor_ValidToken_CallsHandler(t *testing.T) {
	privateKey, publicKey := generateKeyPair(t)
	token := signToken(t, privateKey, "user-1", time.Now().Add(time.Hour))
	interceptor := UnaryInterceptor(publicKey)

	resp, err := callWithAuthHeader(t, interceptor, "Bearer "+token)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if resp != "ok" {
		t.Errorf("resp = %v, want ok", resp)
	}
}

func TestUnaryInterceptor_ValidToken_PropagatesUserID(t *testing.T) {
	privateKey, publicKey := generateKeyPair(t)
	token := signToken(t, privateKey, "user-42", time.Now().Add(time.Hour))
	interceptor := UnaryInterceptor(publicKey)

	ctx := metadata.NewIncomingContext(context.Background(), metadata.Pairs("authorization", "Bearer "+token))

	var gotUserID string
	var gotOK bool
	handler := func(ctx context.Context, req any) (any, error) {
		gotUserID, gotOK = UserIDFromContext(ctx)
		return nil, nil
	}

	_, err := interceptor(ctx, "req", &grpc.UnaryServerInfo{}, handler)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !gotOK || gotUserID != "user-42" {
		t.Errorf("user id in context = (%q, %v), want (user-42, true)", gotUserID, gotOK)
	}
}

func TestUnaryInterceptor_MissingToken_Rejected(t *testing.T) {
	_, publicKey := generateKeyPair(t)
	interceptor := UnaryInterceptor(publicKey)

	_, err := callWithAuthHeader(t, interceptor, "")
	assertUnauthenticated(t, err)
}

func TestUnaryInterceptor_MalformedHeader_Rejected(t *testing.T) {
	_, publicKey := generateKeyPair(t)
	interceptor := UnaryInterceptor(publicKey)

	_, err := callWithAuthHeader(t, interceptor, "not-a-bearer-token")
	assertUnauthenticated(t, err)
}

func TestUnaryInterceptor_ExpiredToken_Rejected(t *testing.T) {
	privateKey, publicKey := generateKeyPair(t)
	token := signToken(t, privateKey, "user-1", time.Now().Add(-time.Hour))
	interceptor := UnaryInterceptor(publicKey)

	_, err := callWithAuthHeader(t, interceptor, "Bearer "+token)
	assertUnauthenticated(t, err)
}

func TestUnaryInterceptor_WrongSignature_Rejected(t *testing.T) {
	privateKey, _ := generateKeyPair(t)
	_, wrongPublicKey := generateKeyPair(t)
	token := signToken(t, privateKey, "user-1", time.Now().Add(time.Hour))
	interceptor := UnaryInterceptor(wrongPublicKey)

	_, err := callWithAuthHeader(t, interceptor, "Bearer "+token)
	assertUnauthenticated(t, err)
}

func assertUnauthenticated(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("error = nil, want Unauthenticated")
	}
	st, ok := status.FromError(err)
	if !ok || st.Code() != codes.Unauthenticated {
		t.Errorf("error = %v, want codes.Unauthenticated", err)
	}
}
