-- Create "event_filters" table
CREATE TABLE "public"."event_filters" (
  "id" uuid NOT NULL,
  "name" character varying(100) NOT NULL,
  "node_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "scope" character varying(20) NOT NULL,
  "contract_address" character varying(64) NULL,
  "statuses" text NOT NULL,
  PRIMARY KEY ("id")
);
-- Create "transaction_filters" table
CREATE TABLE "public"."transaction_filters" (
  "id" uuid NOT NULL,
  "name" character varying(100) NOT NULL,
  "node_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  "identifier_type" character varying(20) NOT NULL,
  "value" text NOT NULL,
  "statuses" text NOT NULL,
  PRIMARY KEY ("id")
);
-- Create "anchor_specifications" table
CREATE TABLE "public"."anchor_specifications" (
  "id" uuid NOT NULL,
  "source" character varying(20) NOT NULL,
  "account_address" character varying(64) NULL,
  "event_name" character varying(150) NULL,
  "filter_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "fk_event_filters_anchor_specification" FOREIGN KEY ("filter_id") REFERENCES "public"."event_filters" ("id") ON UPDATE NO ACTION ON DELETE CASCADE
);
-- Create index "idx_anchor_specifications_filter_id" to table: "anchor_specifications"
CREATE UNIQUE INDEX "idx_anchor_specifications_filter_id" ON "public"."anchor_specifications" ("filter_id");
-- Create "parameter_definitions" table
CREATE TABLE "public"."parameter_definitions" (
  "id" uuid NOT NULL,
  "anchor_specification_id" uuid NULL,
  "type" character varying(20) NOT NULL,
  "position" bigint NOT NULL,
  "length" bigint NULL,
  "outer_id" uuid NULL,
  "parent_parameter_definition_id" uuid NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "fk_anchor_specifications_parameters" FOREIGN KEY ("anchor_specification_id") REFERENCES "public"."anchor_specifications" ("id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "fk_parameter_definitions_fields" FOREIGN KEY ("parent_parameter_definition_id") REFERENCES "public"."parameter_definitions" ("id") ON UPDATE NO ACTION ON DELETE CASCADE,
  CONSTRAINT "fk_parameter_definitions_inner" FOREIGN KEY ("outer_id") REFERENCES "public"."parameter_definitions" ("id") ON UPDATE NO ACTION ON DELETE CASCADE
);
-- Create index "idx_parameter_definitions_outer_id" to table: "parameter_definitions"
CREATE UNIQUE INDEX "idx_parameter_definitions_outer_id" ON "public"."parameter_definitions" ("outer_id");
-- Create "spl_native_specifications" table
CREATE TABLE "public"."spl_native_specifications" (
  "id" uuid NOT NULL,
  "instruction" character varying(50) NOT NULL,
  "mint_address" character varying(64) NULL,
  "filter_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "fk_event_filters_spl_native_specification" FOREIGN KEY ("filter_id") REFERENCES "public"."event_filters" ("id") ON UPDATE NO ACTION ON DELETE CASCADE
);
-- Create index "idx_spl_native_specifications_filter_id" to table: "spl_native_specifications"
CREATE UNIQUE INDEX "idx_spl_native_specifications_filter_id" ON "public"."spl_native_specifications" ("filter_id");
-- Create "sync_states" table
CREATE TABLE "public"."sync_states" (
  "id" uuid NOT NULL,
  "last_processed_slot" bigint NOT NULL,
  "status" character varying(20) NULL,
  "filter_id" uuid NOT NULL,
  "created_at" timestamptz NOT NULL,
  "updated_at" timestamptz NOT NULL,
  PRIMARY KEY ("id"),
  CONSTRAINT "fk_event_filters_sync_state" FOREIGN KEY ("filter_id") REFERENCES "public"."event_filters" ("id") ON UPDATE NO ACTION ON DELETE CASCADE
);
-- Create index "idx_sync_states_event_filter_id" to table: "sync_states"
CREATE UNIQUE INDEX "idx_sync_states_event_filter_id" ON "public"."sync_states" ("filter_id");
