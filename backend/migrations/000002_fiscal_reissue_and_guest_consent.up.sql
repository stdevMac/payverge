-- 1. Guest consent. The two dates record when a guest turned promotions or
--    newsletters on themselves. New rows start without consent. Existing rows
--    keep their values and have no date. The application asks for the date only
--    when a guest joins another venue: a preference without one is then not
--    taken as consent for the new venue. At the venues a guest already had, the
--    stored preferences and opt-ins count as before.
--
-- 2. Fiscal documents. ARCA numbers vouchers per issuer, environment and point
--    of sale, but the old index allowed each number once per venue. After a
--    change of point of sale, or from testing to production, an authorized
--    invoice could not be saved. provider_receipt_id already holds the voucher
--    type, point of sale and number, so it joins the key.
--    Rows written before this migration keep NULL: the environment they were
--    issued in is not known for certain and must not be guessed.
--
-- 3. Correcting an invoice. After a full credit note, the same bill can be
--    invoiced again on purpose. reissue_of_receipt_id is the credited invoice;
--    without one, a bill still gets a single issue job.
--
-- 4. Cash register. idempotency_key is sent by the dashboard with each cash in
--    or out, so a repeated request does not count the money twice.
--
-- 5. Assistant conversations. The two creator columns keep a conversation
--    between its author and the venue's owner. The author of an older
--    conversation is not known: only the owner can open it.
--
-- 6. Past unsubscribes also stop the daily briefing (see the statement below).
--
-- 7. Telegram bot tokens are removed from errors stored by older versions (see
--    the statements below).
--
-- No existing row can break the new unique indexes: the fiscal ones are looser
-- than those they replace, and the cash register one starts without any key. The
-- columns are nullable without a default, so no table is rewritten. Building the
-- indexes blocks writes to the fiscal and cash movement tables for a moment.
BEGIN;

ALTER TABLE public.customer_preferences
    ADD COLUMN promotions_opted_in_at timestamp with time zone,
    ADD COLUMN newsletters_opted_in_at timestamp with time zone,
    ALTER COLUMN receive_promotions SET DEFAULT false,
    ALTER COLUMN receive_newsletters SET DEFAULT false,
    ALTER COLUMN receive_birthday_offers SET DEFAULT false;

ALTER TABLE public.customer_businesses
    ALTER COLUMN opt_in_email SET DEFAULT false;

ALTER TABLE public.fiscal_receipts
    ADD COLUMN environment character varying(16),
    ADD COLUMN issuer_tax_id character varying(64);

ALTER TABLE public.fiscal_jobs
    ADD COLUMN attempted_environment character varying(16),
    ADD COLUMN attempted_issuer_tax_id character varying(64),
    ADD COLUMN reissue_of_receipt_id bigint;

DROP INDEX public.idx_fiscal_receipts_unique_number;

CREATE UNIQUE INDEX idx_fiscal_receipts_unique_document ON public.fiscal_receipts
    USING btree (business_id, country, provider, COALESCE(environment, ''::character varying), COALESCE(issuer_tax_id, ''::character varying), receipt_type, receipt_number, COALESCE(provider_receipt_id, ''::character varying))
    WHERE (receipt_number IS NOT NULL);

DROP INDEX public.idx_fiscal_jobs_bill_issue_unique;

CREATE UNIQUE INDEX idx_fiscal_jobs_bill_issue_unique ON public.fiscal_jobs
    USING btree (bill_id, action, COALESCE(reissue_of_receipt_id, (0)::bigint))
    WHERE ((action)::text = 'issue_receipt'::text);

ALTER TABLE public.cash_register_movements
    ADD COLUMN idempotency_key character varying(64);

CREATE UNIQUE INDEX idx_cash_register_movements_idempotency ON public.cash_register_movements
    USING btree (session_id, idempotency_key)
    WHERE (idempotency_key IS NOT NULL);

ALTER TABLE public.ops_assistant_threads
    ADD COLUMN created_by_user_id bigint,
    ADD COLUMN created_by_staff_id bigint;

-- Up to 1.1.0 an unsubscribe only turned email_enabled off, and the briefing was
-- sent anyway. An account that was never changed cannot match: 1.1.0 created
-- accounts with every preference off, or (the server's first admin) with
-- email_enabled on. updates_enabled and statistics_enabled are what sets the
-- second kind apart: no page of 1.1.0 changes them, so an account with every
-- preference off that turned only its reports on keeps its briefing. An
-- unsubscribe on an account of the first kind left no trace and is not found.
UPDATE public.users SET reports_enabled = false
WHERE email_enabled IS FALSE
  AND updates_enabled IS TRUE
  AND reports_enabled IS TRUE
  AND statistics_enabled IS TRUE;

-- A failed Telegram request was stored with its address, which contains the bot
-- token. config is JSON in a text column; neither the match nor its replacement
-- contains a character that JSON escapes, so it stays valid.
UPDATE public.business_plugins
SET config = regexp_replace(config, '/bot[0-9]+:[A-Za-z0-9_-]+', '/bot[redacted]', 'g')
WHERE config ~ '/bot[0-9]+:[A-Za-z0-9_-]+'
  AND plugin_id IN (SELECT id FROM public.plugins WHERE name = 'telegram');

UPDATE public.plugin_notification_deliveries
SET last_error_message = regexp_replace(last_error_message, '/bot[0-9]+:[A-Za-z0-9_-]+', '/bot[redacted]', 'g')
WHERE last_error_message ~ '/bot[0-9]+:[A-Za-z0-9_-]+';

UPDATE public.plugin_notification_delivery_attempts
SET error_message = regexp_replace(error_message, '/bot[0-9]+:[A-Za-z0-9_-]+', '/bot[redacted]', 'g')
WHERE error_message ~ '/bot[0-9]+:[A-Za-z0-9_-]+';

COMMIT;
