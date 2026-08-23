-- Phase 0 identity reconciliation - read-only, run manually, review before
-- acting.
--
-- Before this platform's Phase 0 fix, opay minted its own independent
-- user_id via a local POST /auth/register that nothing in super-frontend
-- ever called (confirmed by grepping super-frontend/super-app/api-gateway
-- for any caller - none found). Any row in opay's own `users` table is
-- therefore very likely either:
--   (a) manual/API testing during opay's development, or
--   (b) a real customer, but with a user_id opay invented itself - NOT
--       authentication's real user_id, and therefore unreachable by the
--       new user.registered-driven provisioning (UserService.
--       ProvisionCustomer) or any wallet-crediting/payout code going
--       forward.
--
-- This script only lists candidates - it does not delete anything.
-- A row only belongs to a real, working account if its user_id also
-- exists as authentication.users.id (a different database - cross-check
-- manually, or export both id lists and diff them). Do not delete any
-- row here without confirming that first: a false positive means
-- deleting a real customer's wallet/transaction history.

SELECT
    u.user_id,
    u.email,
    u.phone,
    u.created_at,
    w.wallet_id,
    w.balance,
    (SELECT count(*) FROM transactions t WHERE t.wallet_id = w.wallet_id) AS transaction_count
FROM users u
LEFT JOIN wallets w ON w.user_id = u.user_id
ORDER BY u.created_at;

-- Suggested next step once cross-checked against authentication.users.id:
--   any row confirmed NOT present there, AND with transaction_count = 0
--   (never actually used to pay for anything), is safe to delete by hand:
--     DELETE FROM wallets WHERE user_id = '<confirmed-orphan-id>';
--     DELETE FROM users WHERE user_id = '<confirmed-orphan-id>';
--   A row with transaction_count > 0 needs a human decision, not a script
--   - it means someone transacted under an ID authentication doesn't
--   recognize, which is worth understanding before deleting anything.
