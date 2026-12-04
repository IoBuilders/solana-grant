-- Drop index "idx_solana_block_events_node_slot" from table: "solana_block_events"
DROP INDEX "public"."idx_solana_block_events_node_slot";
-- Create index "idx_solana_block_events_node_blockhash" to table: "solana_block_events"
CREATE UNIQUE INDEX "idx_solana_block_events_node_blockhash" ON "public"."solana_block_events" ("node_id", "blockhash");
-- Modify "solana_contract_events" table
ALTER TABLE "public"."solana_contract_events" ADD COLUMN "index" bigint NOT NULL, ADD COLUMN "filter_id" uuid NOT NULL;
-- Create index "idx_solana_contract_event_node_sig_index_name" to table: "solana_contract_events"
CREATE UNIQUE INDEX "idx_solana_contract_event_node_sig_index_name" ON "public"."solana_contract_events" ("node_id", "event_name", "signature", "index");
