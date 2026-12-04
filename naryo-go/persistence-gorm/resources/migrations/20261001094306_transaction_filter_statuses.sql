-- Backfill "transaction_filters" statuses: commitment levels no longer apply to filters (CONFIRMED -> SUCCESS, UNCONFIRMED dropped)
UPDATE "public"."transaction_filters" SET "statuses" = (
  SELECT COALESCE(jsonb_agg(CASE WHEN s = 'CONFIRMED' THEN 'SUCCESS' ELSE s END), '[]'::jsonb)::text
  FROM jsonb_array_elements_text("statuses"::jsonb) AS s
  WHERE s <> 'UNCONFIRMED'
);
