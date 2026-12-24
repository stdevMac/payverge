-- The old indexes are stricter. If a venue used a second point of sale, moved
-- between environments or corrected an invoice after this migration, its fiscal
-- documents do not fit them. Those rows are legal records and are never deleted
-- here: the rollback stops without changing anything. Restore the backup taken
-- before the upgrade instead.
--
-- Two changes to rows are not undone: which accounts had the daily briefing
-- turned off is not recorded, and a removed bot token must not come back.
BEGIN;

DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM public.fiscal_receipts
        WHERE receipt_number IS NOT NULL
        GROUP BY business_id, country, provider, receipt_type, receipt_number
        HAVING count(*) > 1
    ) THEN
        RAISE EXCEPTION 'cannot roll back 000002: a venue has fiscal documents with the same number from different points of sale, issuers or environments; restore the backup taken before the upgrade';
    END IF;
    IF EXISTS (SELECT 1 FROM public.fiscal_jobs WHERE reissue_of_receipt_id IS NOT NULL) THEN
        RAISE EXCEPTION 'cannot roll back 000002: a credited invoice was issued again; restore the backup taken before the upgrade';
    END IF;
END
$$;

DROP INDEX public.idx_fiscal_jobs_bill_issue_unique;

CREATE UNIQUE INDEX idx_fiscal_jobs_bill_issue_unique ON public.fiscal_jobs
    USING btree (bill_id, action)
    WHERE ((action)::text = 'issue_receipt'::text);

DROP INDEX public.idx_fiscal_receipts_unique_document;

CREATE UNIQUE INDEX idx_fiscal_receipts_unique_number ON public.fiscal_receipts
    USING btree (business_id, country, provider, receipt_type, receipt_number)
    WHERE (receipt_number IS NOT NULL);

ALTER TABLE public.fiscal_jobs
    DROP COLUMN reissue_of_receipt_id,
    DROP COLUMN attempted_issuer_tax_id,
    DROP COLUMN attempted_environment;

ALTER TABLE public.fiscal_receipts
    DROP COLUMN issuer_tax_id,
    DROP COLUMN environment;

DROP INDEX public.idx_cash_register_movements_idempotency;

ALTER TABLE public.cash_register_movements
    DROP COLUMN idempotency_key;

ALTER TABLE public.ops_assistant_threads
    DROP COLUMN created_by_staff_id,
    DROP COLUMN created_by_user_id;

ALTER TABLE public.customer_businesses
    ALTER COLUMN opt_in_email SET DEFAULT true;

ALTER TABLE public.customer_preferences
    ALTER COLUMN receive_birthday_offers SET DEFAULT true,
    ALTER COLUMN receive_newsletters SET DEFAULT true,
    ALTER COLUMN receive_promotions SET DEFAULT true,
    DROP COLUMN newsletters_opted_in_at,
    DROP COLUMN promotions_opted_in_at;

COMMIT;
