// Package auth verifies the RS256 JWTs authentication issues, on every
// inbound gRPC call - strict from day one (no permissive/trusted-network
// fallback), since this endpoint moves real money and chowdeck's delivery
// client already attaches a real token for its outbound calls (see
// chowdeck's internal/authclient) - reusing it for payment calls is free.
// Copied verbatim from uber (trip-service)'s internal/auth package, which
// established this pattern first - same cross-repo boundary discipline as
// everything else in this platform (each repo owns its own copy rather
// than importing another service's Go types).
package auth

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
)

// Claims mirrors authentication's own JWT claims shape by field name only -
// this package never imports authentication's Go types (same cross-repo
// boundary discipline every service in this platform follows).
type Claims struct {
	UserID string `json:"user_id"`
	Email  string `json:"email"`
	jwt.RegisteredClaims
}

type contextKey int

const userIDContextKey contextKey = iota

// UserIDFromContext returns the user_id carried by the verified token that
// authorized the current call, if any.
func UserIDFromContext(ctx context.Context) (string, bool) {
	userID, ok := ctx.Value(userIDContextKey).(string)
	return userID, ok
}

// FetchPublicKey fetches and parses authentication's RSA public key from its
// GET /public-key endpoint. Called once at startup, not per-request.
func FetchPublicKey(ctx context.Context, url string) (*rsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("auth: build public key request: %w", err)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("auth: fetch public key: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("auth: fetch public key: unexpected status %d", resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("auth: read public key response: %w", err)
	}

	block, _ := pem.Decode(body)
	if block == nil {
		return nil, errors.New("auth: public key response is not valid PEM")
	}

	key, err := x509.ParsePKIXPublicKey(block.Bytes)
	if err != nil {
		return nil, fmt.Errorf("auth: parse public key: %w", err)
	}

	rsaKey, ok := key.(*rsa.PublicKey)
	if !ok {
		return nil, fmt.Errorf("auth: public key is %T, want RSA", key)
	}

	return rsaKey, nil
}

// UnaryInterceptor rejects any gRPC call without a valid, unexpired,
// RS256-signed Bearer token - strict enforcement, no unauthenticated calls
// allowed through (see docs/system-design.md's trusted-network assumption
// being retired by this interceptor).
func UnaryInterceptor(publicKey *rsa.PublicKey) grpc.UnaryServerInterceptor {
	return func(
		ctx context.Context,
		req any,
		info *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		token, err := bearerToken(ctx)
		if err != nil {
			return nil, status.Error(codes.Unauthenticated, err.Error())
		}

		claims := &Claims{}
		_, err = jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) {
			if t.Method != jwt.SigningMethodRS256 {
				return nil, fmt.Errorf("unexpected signing method: %v", t.Method.Alg())
			}
			return publicKey, nil
		})
		if err != nil {
			return nil, status.Error(codes.Unauthenticated, "invalid token")
		}

		ctx = context.WithValue(ctx, userIDContextKey, claims.UserID)

		return handler(ctx, req)
	}
}

func bearerToken(ctx context.Context) (string, error) {
	md, ok := metadata.FromIncomingContext(ctx)
	if !ok {
		return "", errors.New("missing metadata")
	}

	values := md.Get("authorization")
	if len(values) == 0 {
		return "", errors.New("missing authorization header")
	}

	const prefix = "Bearer "
	if !strings.HasPrefix(values[0], prefix) {
		return "", errors.New("authorization header must be a Bearer token")
	}

	return strings.TrimPrefix(values[0], prefix), nil
}
