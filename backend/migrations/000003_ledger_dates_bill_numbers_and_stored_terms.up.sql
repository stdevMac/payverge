-- New columns are nullable or have a constant default. No amount of a bill,
-- payment or order changes. Only bills is written in full, to number the bills
-- it already holds; the other statements touch few rows.
--
-- 1. payment_adjustments: one dated row for each partial provider refund,
--    dispute and dispute that was won. Until now they only lowered the amount
--    of the payment, which moved them to the day of the sale. Older ones have
--    no recorded date: they get no row and stay on the day of the sale.
--
-- 2. bills.display_number: a short number per venue that staff and guests both
--    see. Existing bills are numbered in the order they were created.
--    business_sequences holds the last number given out.
--
-- 3. bills.tax_rate and service_fee_rate: the rates a bill is priced with.
--    Bills that can still change take the venue's rates, which is what they are
--    priced with today. Finished bills stay empty: their rate is not known.
--
-- 4. What a refund took back from a guest (customer_visits) and gave back
--    (bills.loyalty_points_returned). refund_baseline_cents is what was missing
--    from a bill at the time of the upgrade: owners may have corrected those by
--    hand, so it is never taken back.
--
-- 5. time_entries.pay_rate_cents: the rate hours were approved at. Approved
--    hours take today's rate, which is what reports show for them now. Without
--    a rate it stays empty, and a rate entered later still applies.
--
-- 6. Offer terms on a discount line, print language, daily briefing per venue,
--    a phone number that belongs to the venue, when a guest opened the wallet
--    for a USDC quote, which share of a split bill it pays and how much of it
--    is not a tip, and when staff were told about a guest order. Existing
--    orders count as announced.
--
-- 7. fiscal_jobs.environment: an invoice issued in the tax authority's testing
--    environment no longer uses up the bill's only issue job. Production and
--    unknown environments still share one, so a bill cannot be invoiced twice
--    for real.
--
-- 8. Opening stock gets its own movement type, and a reason staff wrote for a
--    void no longer stays on the order, where the guest could read it.
BEGIN;

-- Take every lock at the start, in the order the tables were created. pg_dump
-- locks them in the same order, so a backup that starts now waits instead of
-- ending in a deadlock.
LOCK TABLE
    public.bill_items,
    public.bills,
    public.businesses,
    public.crypto_payment_quotes,
    public.customer_businesses,
    public.customer_visits,
    public.fiscal_jobs,
    public.inventory_movements,
    public.orders,
    public.payments,
    public.time_entries
    IN ACCESS EXCLUSIVE MODE;

-- 1. Dated provider refunds and disputes
CREATE TABLE public.payment_adjustments (
    id bigserial PRIMARY KEY,
    business_id bigint NOT NULL,
    bill_id bigint NOT NULL,
    payment_id bigint NOT NULL,
    kind character varying(32) NOT NULL,
    amount_cents bigint DEFAULT 0 NOT NULL,
    tip_cents bigint DEFAULT 0 NOT NULL,
    provider_reference character varying(255),
    occurred_at timestamp with time zone NOT NULL,
    created_at timestamp with time zone DEFAULT now() NOT NULL,
    CONSTRAINT payment_adjustments_kind_check CHECK (kind IN ('refund', 'dispute', 'dispute_won')),
    CONSTRAINT payment_adjustments_sign_check CHECK (
        (amount_cents <> 0 OR tip_cents <> 0)
        AND CASE WHEN kind = 'dispute_won'
            THEN amount_cents >= 0 AND tip_cents >= 0
            ELSE amount_cents <= 0 AND tip_cents <= 0 END),
    CONSTRAINT payment_adjustments_business_id_fkey FOREIGN KEY (business_id) REFERENCES public.businesses(id) ON DELETE CASCADE,
    CONSTRAINT payment_adjustments_bill_id_fkey FOREIGN KEY (bill_id) REFERENCES public.bills(id) ON DELETE CASCADE,
    CONSTRAINT payment_adjustments_payment_id_fkey FOREIGN KEY (payment_id) REFERENCES public.payments(id) ON DELETE CASCADE
);

CREATE INDEX idx_payment_adjustments_business_occurred ON public.payment_adjustments USING btree (business_id, occurred_at);
CREATE INDEX idx_payment_adjustments_bill_id ON public.payment_adjustments USING btree (bill_id);
CREATE INDEX idx_payment_adjustments_payment_id ON public.payment_adjustments USING btree (payment_id);

-- The bill list finds bills refunded in part from these few payments, also from
-- before the upgrade, which have no row above.
CREATE INDEX idx_payments_provider_refunded ON public.payments USING btree (bill_id) WHERE (provider_refunded_cents > 0);

-- A provider checkout is an alternative payment and, once paid, a payment too.
-- The view shows the payment, so nobody adds the same money up twice.
CREATE OR REPLACE VIEW public.payment_events AS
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
    p.updated_at,
    p.provider_refunded_cents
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
    ap.updated_at,
    (0)::bigint AS provider_refunded_cents
FROM public.alternative_payments ap
JOIN public.bills b ON b.id = ap.bill_id
WHERE NOT EXISTS (
    SELECT 1 FROM public.payments recorded
    WHERE recorded.tx_hash = 'plugin_'::text || ap.participant_addr
      AND recorded.bill_id = ap.bill_id);

-- 2, 3, 4. Bills
CREATE TABLE public.business_sequences (
    business_id bigint NOT NULL,
    name character varying(32) NOT NULL,
    last_value bigint DEFAULT 0 NOT NULL,
    CONSTRAINT business_sequences_pkey PRIMARY KEY (business_id, name),
    CONSTRAINT business_sequences_business_id_fkey FOREIGN KEY (business_id) REFERENCES public.businesses(id) ON DELETE CASCADE
);

ALTER TABLE public.bills
    ADD COLUMN display_number bigint,
    ADD COLUMN tax_rate numeric,
    ADD COLUMN service_fee_rate numeric,
    ADD COLUMN loyalty_points_returned bigint DEFAULT 0 NOT NULL;

-- Updating every bill would also write each row into some thirty indexes, which
-- took minutes on 300,000 bills. Changing the column's type with an expression
-- writes the table once and builds each index once.
CREATE TEMPORARY TABLE bill_numbers ON COMMIT DROP AS
SELECT id, row_number() OVER (PARTITION BY business_id ORDER BY created_at NULLS FIRST, id) AS number
FROM public.bills;

ALTER TABLE pg_temp.bill_numbers ADD PRIMARY KEY (id);

CREATE FUNCTION pg_temp.bill_number(bigint) RETURNS bigint LANGUAGE sql STABLE
    AS 'SELECT number FROM pg_temp.bill_numbers WHERE id = $1';

ALTER TABLE public.bills
    ALTER COLUMN display_number TYPE bigint USING pg_temp.bill_number(id);

DROP FUNCTION pg_temp.bill_number(bigint);

UPDATE public.bills b
SET tax_rate = COALESCE(v.tax_rate, 0),
    service_fee_rate = COALESCE(v.service_fee_rate, 0)
FROM public.businesses v
WHERE v.id = b.business_id AND b.status IN ('open', 'partial');

INSERT INTO public.business_sequences (business_id, name, last_value)
SELECT business_id, 'bill', max(display_number) FROM public.bills GROUP BY business_id;

CREATE UNIQUE INDEX idx_bills_business_display_number ON public.bills USING btree (business_id, display_number);

ALTER TABLE public.customer_visits
    ADD COLUMN reversed_amount_cents bigint DEFAULT 0 NOT NULL,
    ADD COLUMN reversed_points bigint DEFAULT 0 NOT NULL,
    ADD COLUMN refund_baseline_cents bigint DEFAULT 0 NOT NULL;

UPDATE public.customer_visits v
SET refund_baseline_cents = round(v.amount_spent * 100)::bigint - COALESCE(b.paid_amount, 0)
FROM public.bills b
WHERE b.id = v.bill_id
  AND round(v.amount_spent * 100)::bigint > COALESCE(b.paid_amount, 0);

-- 5. Pay rate, by the rule GetApprovedWorkedMinutes uses
ALTER TABLE public.time_entries
    ADD COLUMN pay_rate_cents bigint;

UPDATE public.time_entries te
SET pay_rate_cents = r.rate
FROM (
    SELECT e.id,
        COALESCE(NULLIF(worked.pay_rate_cents, 0), NULLIF(sp.pay_rate_cents, 0),
            CASE WHEN COALESCE(s.employment_type, '') <> 'salaried' THEN s.hourly_rate_cents END) AS rate
    FROM public.time_entries e
    LEFT JOIN public.staff_positions sp ON sp.business_id = e.business_id AND sp.staff_id = e.staff_id AND sp.is_primary
    LEFT JOIN public.shifts sh ON sh.id = e.shift_id AND sh.business_id = e.business_id
    LEFT JOIN public.staff_positions worked ON worked.business_id = e.business_id AND worked.staff_id = e.staff_id AND worked.position_id = sh.position_id
    LEFT JOIN public.staff s ON s.id = e.staff_id AND s.business_id = e.business_id
    WHERE e.status = 'approved'
) r
WHERE r.id = te.id AND r.rate > 0;

-- 6. Single columns
ALTER TABLE public.bill_items
    ADD COLUMN discount_terms jsonb;

ALTER TABLE public.businesses
    ADD COLUMN print_language character varying(16),
    ADD COLUMN daily_briefing_enabled boolean DEFAULT true NOT NULL;

ALTER TABLE public.customer_businesses
    ADD COLUMN contact_phone text;

ALTER TABLE public.crypto_payment_quotes
    ADD COLUMN submitted_at timestamp with time zone,
    ADD COLUMN split_share_id bigint,
    ADD COLUMN bill_cents bigint,
    ADD COLUMN payer_guest_session character varying(64);

-- A default that is constant for the statement fills existing rows without
-- writing them. New orders start empty.
ALTER TABLE public.orders
    ADD COLUMN announced_at timestamp with time zone DEFAULT now();
ALTER TABLE public.orders
    ALTER COLUMN announced_at DROP DEFAULT;

-- 7. Fiscal jobs. Only a finished job whose document is known to be from
-- testing is marked: one that still runs could end up in production.
ALTER TABLE public.fiscal_jobs
    ADD COLUMN environment character varying(16);

UPDATE public.fiscal_jobs j
SET environment = r.environment
FROM public.fiscal_receipts r
WHERE r.id = j.produced_receipt_id
  AND j.action = 'issue_receipt'
  AND j.status = 'authorized'
  AND r.status IN ('authorized', 'credited')
  AND r.environment IS NOT NULL;

DROP INDEX public.idx_fiscal_jobs_bill_issue_unique;

CREATE UNIQUE INDEX idx_fiscal_jobs_bill_issue_unique ON public.fiscal_jobs
    USING btree (bill_id, action, COALESCE(reissue_of_receipt_id, (0)::bigint), ((COALESCE(environment, ''::character varying))::text = 'sandbox'::text))
    WHERE ((action)::text = 'issue_receipt'::text);

-- 8. Existing rows
UPDATE public.inventory_movements
SET movement_type = 'opening'
WHERE movement_type = 'correction' AND reason = 'Initial stock level';

-- The history entry of a void names the order it cancelled in its details.
UPDATE public.orders o
SET cancel_reason = ''
FROM (
    SELECT business_id, reason,
        CASE WHEN pg_input_is_valid(details, 'jsonb') THEN details::jsonb END AS details
    FROM public.bill_history_events
    WHERE event_type = 'bill_item.voided' AND reason <> ''
) e
WHERE o.status = 'cancelled'
  AND o.business_id = e.business_id
  AND o.cancel_reason = e.reason
  AND e.details ->> 'order_cancelled' = 'true'
  AND e.details ->> 'order_id' = o.id::text;

COMMIT;
