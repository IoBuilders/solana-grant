-- Modify "event_filters" table
ALTER TABLE "public"."event_filters" DROP COLUMN "statuses";
-- Modify "solana_contract_events" table: rename (not drop/add) to keep existing rows
ALTER TABLE "public"."solana_contract_events" RENAME COLUMN "status" TO "commitment";
-- Backfill the renamed commitment level
UPDATE "public"."solana_contract_events" SET "commitment" = 'UNCONFIRMED' WHERE "commitment" = 'PROCESSED';
