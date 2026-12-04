-- Modify "event_consumers" table
ALTER TABLE "public"."event_consumers" ALTER COLUMN "type" TYPE character varying(500);
-- Modify "event_stores" table
ALTER TABLE "public"."event_stores" ALTER COLUMN "type" TYPE character varying(500);
