package config

import (
	"fmt"
	"log"
	"os"

	"github.com/joho/godotenv"
)

type Config struct {
	Port     string
	GRPCPort string
	DBURL    string

	MONNIFY_API_KEY       string
	MONNIFY_SECRET_KEY    string
	MONNIFY_CONTRACT_CODE string
	MONNIFY_BASE_URL      string

	PAYSTACK_SECRET_KEY     string
	PAYSTACK_BASE_URL       string
	PAYSTACK_PREFERRED_BANK string

	NATSURL string

	// AuthPublicKeyURL points at authentication's GET /public-key endpoint,
	// used to verify inbound gRPC calls' JWTs (strict - calls without a
	// valid token are rejected).
	AuthPublicKeyURL string
}

func Load() (*Config, error) {
	if err := godotenv.Load(); err != nil {
		log.Println("No .env file found")
	}

	cfg := &Config{
		Port:                  os.Getenv("PORT"),
		GRPCPort:              getEnv("GRPC_PORT", "50052"),
		DBURL:                 os.Getenv("DB_URL"),
		MONNIFY_API_KEY:       os.Getenv("MONNIFY_API_KEY"),
		MONNIFY_SECRET_KEY:    os.Getenv("MONNIFY_SECRET_KEY"),
		MONNIFY_CONTRACT_CODE: os.Getenv("MONNIFY_CONTRACT_CODE"),
		MONNIFY_BASE_URL:      os.Getenv("MONNIFY_BASE_URL"),

		PAYSTACK_SECRET_KEY: os.Getenv("PAYSTACK_SECRET_KEY"),
		PAYSTACK_BASE_URL:   getEnv("PAYSTACK_BASE_URL", "https://api.paystack.co"),
		// wema-bank: Paystack's own docs list Wema Bank and Titan Paystack
		// as the currently-supported banks for a Dedicated Virtual
		// Account - wema-bank is the more commonly used default.
		PAYSTACK_PREFERRED_BANK: getEnv("PAYSTACK_PREFERRED_BANK", "wema-bank"),

		NATSURL:          os.Getenv("NATS_URL"),
		AuthPublicKeyURL: os.Getenv("AUTH_PUBLIC_KEY_URL"),
	}

	if err := cfg.validate(); err != nil {
		return nil, err
	}

	return cfg, nil
}

// validate fails loudly on a missing required var, rather than letting a
// payment-provider misconfiguration surface later as an opaque runtime
// failure on first use (e.g. the first CreateReservedAccount/
// CreateCustomer call, mid-signup). DBURL/NATSURL/AuthPublicKeyURL aren't
// re-checked here - they already fail loudly at their own point of use
// (pgxpool.Ping, nats.Connect, auth.FetchPublicKey, all called
// immediately after Load() in cmd/main.go) with an error that already
// names what failed.
func (c *Config) validate() error {
	switch {
	case c.MONNIFY_API_KEY == "":
		return fmt.Errorf("config: MONNIFY_API_KEY is required")
	case c.MONNIFY_SECRET_KEY == "":
		return fmt.Errorf("config: MONNIFY_SECRET_KEY is required")
	case c.MONNIFY_CONTRACT_CODE == "":
		return fmt.Errorf("config: MONNIFY_CONTRACT_CODE is required")
	case c.MONNIFY_BASE_URL == "":
		return fmt.Errorf("config: MONNIFY_BASE_URL is required")
	case c.PAYSTACK_SECRET_KEY == "":
		return fmt.Errorf("config: PAYSTACK_SECRET_KEY is required")
	case c.PAYSTACK_BASE_URL == "":
		return fmt.Errorf("config: PAYSTACK_BASE_URL is required")
	}
	return nil
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
