-- The old CHECK has no place for a creative waiting in review, so 'ready' and
-- 'approved' rows become 'dismissed': the creative, caption and image stay on
-- the row, and the operator can bring the suggestion back with Restore. The
-- review step itself is lost; migrating up again does not bring it back.
BEGIN;

UPDATE public.marketing_activities
SET status = 'dismissed',
    dismissed_at = COALESCE(dismissed_at, updated_at)
WHERE status IN ('ready', 'approved');

ALTER TABLE public.marketing_activities
    DROP CONSTRAINT marketing_activities_status_check,
    ADD CONSTRAINT marketing_activities_status_check CHECK (
        (status)::text = ANY (ARRAY[
            ('posted'::character varying)::text,
            ('dismissed'::character varying)::text
        ])
    );

COMMIT;
