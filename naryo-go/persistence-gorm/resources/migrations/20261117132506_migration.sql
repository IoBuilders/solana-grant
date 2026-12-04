-- Create "event_stores" table
CREATE TABLE "public"."event_stores" (
  "id" uuid NOT NULL,
  "type" character varying(255) NOT NULL,
  "payload" json NOT NULL,
  "trace_parent" character varying(55) NOT NULL,
  "publication_type" character varying(10) NOT NULL DEFAULT 'MEMORY',
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id")
);
-- Create "event_consumers" table
CREATE TABLE "public"."event_consumers" (
  "id" uuid NOT NULL,
  "type" character varying(255) NOT NULL,
  "status" character varying(10) NOT NULL,
  "event_store_id" uuid NOT NULL,
  "error_details" character varying(5000) NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "fk_event_stores_event_consumers" FOREIGN KEY ("event_store_id") REFERENCES "public"."event_stores" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION
);
-- Create index "idx_event_consumers_status" to table: "event_consumers"
CREATE INDEX "idx_event_consumers_status" ON "public"."event_consumers" ("status");
