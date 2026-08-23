-- ===========================
--users 
--===========================
CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE TABLE IF NOT EXISTS users(
    user_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
first_name TEXT NOT NULL,
last_name TEXT NOT NULL,
email TEXT NOT NULL UNIQUE,
phone TEXT NOT NULL UNIQUE,
password_hash TEXT NULL,
status TEXT NOT NULL DEFAULT 'ACTIVE',
created_at TIMESTAMP NOT NULL DEFAULT NOW(),
updated_at TIMESTAMP NOT NULL DEFAULT NOW()
);






-- ===========================
-- WALLETS
-- ===========================
 CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE TABLE IF NOT EXISTS wallets (
    wallet_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
   user_id UUID NOT NULL UNIQUE,
    balance NUMERIC(18,2) NOT NULL DEFAULT 0.00,
    currency TEXT NOT NULL DEFAULT 'NGN',
    status TEXT NOT NULL DEFAULT 'ACTIVE',
    created_at TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP NOT NULL DEFAULT NOW()
);

-- ===========================
-- VIRTUAL ACCOUNTS
-- ===========================
 CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE TABLE IF NOT EXISTS virtual_accounts (
    virtual_account_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
   user_id UUID NOT NULL UNIQUE,
    account_number TEXT NOT NULL UNIQUE,
    bank_code TEXT NOT NULL,
    provider TEXT NOT NULL,
    provider_account_id TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'ACTIVE',
    created_at TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP NOT NULL DEFAULT NOW()
);

ALTER TABLE virtual_accounts
ADD COLUMN IF NOT EXISTS account_name TEXT,
ADD COLUMN IF NOT EXISTS bank_name TEXT;

-- Multi-provider virtual accounts: every user now gets one virtual
-- account per registered payment provider (Monnify AND Paystack), not
-- just one, so depositors can choose which bank account to fund. The
-- original CREATE TABLE above made user_id UNIQUE on its own - that
-- would reject a second provider's account for the same user. Drop it
-- and enforce uniqueness on (user_id, provider) instead, so exactly one
-- row per user per provider is still guaranteed. virtual_accounts_user_id_key
-- is Postgres' own default name for an inline single-column UNIQUE
-- constraint (<table>_<column>_key) - if this repo's actual deployed
-- schema ever used a custom constraint name instead, this DROP silently
-- no-ops (IF EXISTS) and the old single-column constraint would still be
-- in effect; confirm via \d virtual_accounts on the real database if a
-- second provider's account creation unexpectedly fails as a duplicate.
ALTER TABLE virtual_accounts DROP CONSTRAINT IF EXISTS virtual_accounts_user_id_key;
CREATE UNIQUE INDEX IF NOT EXISTS virtual_accounts_user_id_provider_key
    ON virtual_accounts (user_id, provider);

-- ===========================
-- TRANSACTIONS
-- ===========================
 CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE TABLE IF NOT EXISTS transactions (
    transaction_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    wallet_id UUID NOT NULL,
    amount NUMERIC(18,2) NOT NULL,
    type TEXT NOT NULL,
    status TEXT NOT NULL DEFAULT 'PENDING',
    balance_before NUMERIC(18,2) NOT NULL,
    balance_after NUMERIC(18,2) NOT NULL,
    service_type TEXT NOT NULL,
    service_order_id TEXT NOT NULL,
    payment_provider TEXT NOT NULL,
    metadata JSONB,
    created_at TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP NOT NULL DEFAULT NOW()


);

-- internal/repository/transaction_repository.go's Create/GetByReference
-- already read and write `reference`/`service_reference`/
-- `provider_account_id`, which this table never had - additive fix, not
-- dropping the unused service_order_id column to minimize risk. The unique
-- index makes (service_type, service_reference) a natural idempotency key:
-- a retried capture for the same order_id finds its own prior row instead
-- of debiting the wallet twice.
ALTER TABLE transactions
ADD COLUMN IF NOT EXISTS reference TEXT,
ADD COLUMN IF NOT EXISTS service_reference TEXT,
ADD COLUMN IF NOT EXISTS provider_account_id TEXT;

CREATE UNIQUE INDEX IF NOT EXISTS transactions_service_type_service_reference_key
    ON transactions (service_type, service_reference);

-- service_order_id above is NOT NULL with no default, but nothing in the
-- codebase writes to it any more (superseded by service_reference/
-- reference, same "additive fix, not dropping the unused column" note
-- above) - every transactions insert (i.e. every CapturePayment call,
-- opay's one documented public gRPC RPC) was failing on this constraint.
-- Found live-testing the api-gateway repo's REST<->gRPC translation
-- against this endpoint. Relaxing the constraint, not dropping the
-- column, for the same "minimize risk" reasoning as above.
ALTER TABLE transactions ALTER COLUMN service_order_id DROP NOT NULL;

-- TransactionRepository.GetByReference (every idempotency pre-check in
-- this codebase - OrderPaymentService.Capture, TripSettlementService.
-- Handle, WebhookService.CreditDeposit - reads this column) had no actual
-- DB-level uniqueness of its own; the only real constraint enforced was
-- the one above, on the different (service_type, service_reference) pair.
-- Correctness only held because every writer happens to keep reference
-- consistent with those two columns by convention - nothing stopped a
-- future write path from breaking that invariant and silently defeating
-- every idempotency check in the codebase. A plain unique index (not
-- NOT NULL - Postgres already treats multiple NULLs as distinct, so this
-- is safe even if some row somehow has none) closes that gap directly on
-- the column the application code actually queries.
CREATE UNIQUE INDEX IF NOT EXISTS transactions_reference_key
    ON transactions (reference);

-- ===========================
-- PLATFORM LEDGER
-- ===========================
CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE TABLE IF NOT EXISTS platform_ledger (
        pltform_ledger_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    reference TEXT NOT NULL UNIQUE,
   transaction_id UUID NOT NULL UNIQUE,
    amount NUMERIC(18,2) NOT NULL,
    status TEXT NOT NULL DEFAULT 'HELD',
    service_type TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMP NOT NULL DEFAULT NOW()

);

-- ===========================
-- IDEMPOTENCY KEYS
-- ===========================
CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE TABLE IF NOT EXISTS idempotency_keys (
    idempotency_key_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    idempotency_key TEXT NOT NULL UNIQUE,
    operation TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT NOW()
);

-- ===========================
-- WALLETS: owner_type (Phase 1 - driver/restaurant earnings wallets)
-- ===========================
-- Every wallet up to now was implicitly a CUSTOMER (paying-in) wallet.
-- Someone who is also a driver or restaurant now needs a second, separate
-- wallet under the same user_id for what they've EARNED, not what they've
-- paid in - owner_type distinguishes the two. No CHECK constraint, same
-- convention as every other status/type column in this file (e.g.
-- wallets.status, transactions.type) - enforced in application code
-- (internal/model's OwnerType* constants), not the database.
-- Accepted values: CUSTOMER, DRIVER, RESTAURANT, PLATFORM.
ALTER TABLE wallets ADD COLUMN IF NOT EXISTS owner_type TEXT NOT NULL DEFAULT 'CUSTOMER';

-- Drop the old single-column uniqueness (one wallet per user_id, full
-- stop) and enforce it per owner_type instead - same "additive fix" move
-- already made for virtual_accounts above when it went multi-provider.
ALTER TABLE wallets DROP CONSTRAINT IF EXISTS wallets_user_id_key;
CREATE UNIQUE INDEX IF NOT EXISTS wallets_user_id_owner_type_key
    ON wallets (user_id, owner_type);

-- One sentinel PLATFORM wallet holds retained commission (see split_rules/
-- commission_ledger below) - not tied to a real person, hence the fixed
-- all-zero sentinel user_id rather than a real user's.
INSERT INTO wallets (user_id, owner_type, balance, currency, status)
VALUES ('00000000-0000-0000-0000-000000000000', 'PLATFORM', 0.00, 'NGN', 'ACTIVE')
ON CONFLICT (user_id, owner_type) DO NOTHING;

-- ===========================
-- SPLIT RULES (Phase 1 - configurable platform commission)
-- ===========================
-- The actual commission percentage is a business decision that hasn't
-- been made yet (see this platform's wallet/dashboard plan) - this table
-- is the mechanism, deliberately shipped with zero rows. SplitService
-- falls back to a 0-basis-point (100% to the earner) default whenever no
-- row matches, so earnings crediting works correctly from day one without
-- a human having to pick a number first. New rows on any change, never
-- mutated in place, so history stays reconstructable.
CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE TABLE IF NOT EXISTS split_rules (
    split_rule_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    service_type TEXT NOT NULL,
    owner_id UUID,
    platform_commission_bp INTEGER NOT NULL,
    effective_from TIMESTAMP NOT NULL DEFAULT NOW(),
    effective_to TIMESTAMP,
    active BOOLEAN NOT NULL DEFAULT TRUE,
    created_by TEXT,
    created_at TIMESTAMP NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS split_rules_lookup_idx
    ON split_rules (service_type, owner_id, active);

-- ===========================
-- COMMISSION LEDGER (Phase 1)
-- ===========================
-- One row per earnings credit (driver or restaurant), snapshotting the
-- split actually applied at the time - never recompute from split_rules'
-- current state after the fact, since that rule may have since changed.
-- transaction_id points at the "credit" row this ledger entry explains
-- (see transactions table above) - not a foreign key, same convention
-- this file already uses everywhere else (no FK constraints anywhere in
-- this schema; application code is the source of truth for referential
-- integrity, cross-checked via transaction_id when needed).
CREATE EXTENSION IF NOT EXISTS pgcrypto;
CREATE TABLE IF NOT EXISTS commission_ledger (
    ledger_id UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    transaction_id UUID NOT NULL,
    split_rule_id UUID,
    gross_amount_cents BIGINT NOT NULL,
    commission_amount_cents BIGINT NOT NULL,
    net_amount_cents BIGINT NOT NULL,
    owner_type TEXT NOT NULL,
    service_type TEXT NOT NULL,
    created_at TIMESTAMP NOT NULL DEFAULT NOW()
);
CREATE INDEX IF NOT EXISTS commission_ledger_transaction_id_idx
    ON commission_ledger (transaction_id);