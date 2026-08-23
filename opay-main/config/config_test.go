package config

import "testing"

func validConfig() *Config {
	return &Config{
		MONNIFY_API_KEY:       "key",
		MONNIFY_SECRET_KEY:    "secret",
		MONNIFY_CONTRACT_CODE: "contract",
		MONNIFY_BASE_URL:      "https://sandbox.monnify.com",
		PAYSTACK_SECRET_KEY:   "sk_test_xxx",
		PAYSTACK_BASE_URL:     "https://api.paystack.co",
	}
}

func TestConfig_Validate_PassesWithAllRequiredFields(t *testing.T) {
	if err := validConfig().validate(); err != nil {
		t.Errorf("validate() = %v, want nil for a fully populated config", err)
	}
}

func TestConfig_Validate_FailsOnMissingRequiredFields(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*Config)
	}{
		{"missing Monnify API key", func(c *Config) { c.MONNIFY_API_KEY = "" }},
		{"missing Monnify secret key", func(c *Config) { c.MONNIFY_SECRET_KEY = "" }},
		{"missing Monnify contract code", func(c *Config) { c.MONNIFY_CONTRACT_CODE = "" }},
		{"missing Monnify base URL", func(c *Config) { c.MONNIFY_BASE_URL = "" }},
		{"missing Paystack secret key", func(c *Config) { c.PAYSTACK_SECRET_KEY = "" }},
		{"missing Paystack base URL", func(c *Config) { c.PAYSTACK_BASE_URL = "" }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := validConfig()
			tt.mutate(cfg)
			if err := cfg.validate(); err == nil {
				t.Error("validate() = nil, want an error for a missing required field")
			}
		})
	}
}
