-- The old index allows one issue job per bill in all environments. A bill that
-- was invoiced in testing and in production does not fit it. Those rows are
-- legal records and are never deleted here: the rollback stops without changing
-- anything. Restore the backup taken before the upgrade instead.
--
-- What the previous version cannot hold is lost: bill numbers, the dates of
-- provider refunds and disputes (their amounts stay on the day of the sale),
-- stored rates and offer terms, the print language, venues without the daily
-- briefing, and phone numbers a venue entered for its guests. The reason of a
-- void is not written back to the order; it is in the bill history.
BEGIN;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM public.fiscal_jobs
        WHERE action = 'issue_receipt'
        GROUP BY bill_id, COALESCE(reissue_of_receipt_id, 0)
        HAVING count(*) > 1
    ) THEN
        RAISE EXCEPTION 'cannot roll back 000003: a bill was invoiced in the testing and in the production environment; restore the backup taken before the upgrade';
    END IF;
END
$$;

UPDATE public.inventory_movements
SET movement_type = 'correction'
WHERE movement_type = 'opening';

DROP INDEX public.idx_fiscal_jobs_bill_issue_unique;

CREATE UNIQUE INDEX idx_fiscal_jobs_bill_issue_unique ON public.fiscal_jobs
    USING btree (bill_id, action, COALESCE(reissue_of_receipt_id, (0)::bigint))
    WHERE ((action)::text = 'issue_receipt'::text);

ALTER TABLE public.fiscal_jobs
    DROP COLUMN environment;

ALTER TABLE public.orders
    DROP COLUMN announced_at;

ALTER TABLE public.crypto_payment_quotes
    DROP COLUMN payer_guest_session,
    DROP COLUMN bill_cents,
    DROP COLUMN split_share_id,
    DROP COLUMN submitted_at;

ALTER TABLE public.customer_businesses
    DROP COLUMN contact_phone;

ALTER TABLE public.businesses
    DROP COLUMN daily_briefing_enabled,
    DROP COLUMN print_language;

ALTER TABLE public.bill_items
    DROP COLUMN discount_terms;

ALTER TABLE public.time_entries
    DROP COLUMN pay_rate_cents;

ALTER TABLE public.customer_visits
    DROP COLUMN refund_baseline_cents,
    DROP COLUMN reversed_points,
    DROP COLUMN reversed_amount_cents;

DROP INDEX public.idx_bills_business_display_number;

ALTER TABLE public.bills
    DROP COLUMN loyalty_points_returned,
    DROP COLUMN service_fee_rate,
    DROP COLUMN tax_rate,
    DROP COLUMN display_number;

DROP TABLE public.business_sequences;

-- CREATE OR REPLACE cannot remove a column.
DROP VIEW public.payment_events;

CREATE VIEW public.payment_events AS
SELECT p.id,
    'payments'::text AS source_table,
    p.bill_id,
    b.business_id,
    COALESCE(p.payment_method, ''::text) AS method,
    COALESCE(p.status, ''::text) AS status,
    COALESCE(p.amount, (0)::bigint) AS amount_cents,
    COALESCE(p.tip_amount, (0)::bigint) AS tip_cents,
    ''::text AS currency,
    COALESCE(p.payer_addr, ''::text) AS payer_ref,
    COALESCE(p.tx_hash, ''::text) AS external_ref,
    p.created_at,
    p.updated_at
FROM public.payments p
JOIN public.bills b ON b.id = p.bill_id
UNION ALL
SELECT ap.id,
    'alternative_payments'::text AS source_table,
    ap.bill_id,
    b.business_id,
    COALESCE(ap.payment_method, ''::text) AS method,
    COALESCE(ap.status, ''::text) AS status,
    COALESCE(ap.amount, (0)::bigint) AS amount_cents,
    COALESCE(ap.tip_amount_cents, (0)::bigint) AS tip_cents,
    ''::text AS currency,
    COALESCE(NULLIF(ap.participant_name, ''::text), ap.participant_addr, ''::text) AS payer_ref,
    COALESCE(ap.idempotency_key, ''::text) AS external_ref,
    ap.created_at,
    ap.updated_at
FROM public.alternative_payments ap
JOIN public.bills b ON b.id = ap.bill_id;

DROP INDEX public.idx_payments_provider_refunded;

DROP TABLE public.payment_adjustments;

COMMIT;
