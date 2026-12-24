-- The marketing review handoff writes status 'ready' (creative handed to the
-- owner) and 'approved' (owner agreed), but the baseline CHECK accepted only
-- 'posted' and 'dismissed', so both steps failed with a constraint error.
--
-- Widening the list cannot reject an existing row. ALTER TABLE takes an
-- ACCESS EXCLUSIVE lock and reads this one table once to validate the new
-- CHECK; it rewrites nothing. The table holds one row per handled suggestion.
--
-- The casts are spelled the way pg_dump prints them, so a database that ran
-- this file and one bootstrapped from the regenerated baseline match exactly.
BEGIN;

ALTER TABLE public.marketing_activities
    DROP CONSTRAINT marketing_activities_status_check,
    ADD CONSTRAINT marketing_activities_status_check CHECK (
        (status)::text = ANY (ARRAY[
            ('posted'::character varying)::text,
            ('dismissed'::character varying)::text,
            ('ready'::character varying)::text,
            ('approved'::character varying)::text
        ])
    );

COMMIT;
