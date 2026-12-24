-- 1. Guest consent. The two dates record when a guest turned promotions or
--    newsletters on themselves. New rows start without consent. Existing rows
--    keep their values: the application only counts a preference as consent when
--    its date is set.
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
-- No existing row can break the new unique indexes: each is looser than the one
-- it replaces. The columns are nullable without a default, so nothing is
-- rewritten. Building the indexes blocks writes to the two fiscal tables for a
-- moment; they hold one row per fiscal document or job.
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

COMMIT;
