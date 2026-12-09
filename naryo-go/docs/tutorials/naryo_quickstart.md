# Naryo-go Quickstart: Solana

This guide will show you how to quickly set up naryo-go to capture an event from a Solana program
and broadcast it to a mock backend. You'll see naryo-go in action in just a few simple steps!

## Requirements

- Docker & Docker Compose
- Git

## Step 1: Deploy Your Local Environment

From a clone of this repository, start the quickstart environment using Docker Compose:

```bash
make example-quickstart
```

This command deploys the following components:

- **Postgres**: naryo-go's event/filter store.
- **[surfpool](https://github.com/solana-foundation/surfpool)**: A local Solana node that forks
  mainnet accounts on demand; Step 2 deploys the watched program onto it, with no real network
  access or funded keys needed. It's built locally from
  [`docker/surfpool-yellowstone`](../../docker/surfpool-yellowstone/Dockerfile) with the
  [Yellowstone gRPC](https://github.com/rpcpool/yellowstone-grpc) plugin, so it serves JSON-RPC on
  port 8899 and Yellowstone gRPC on port 10000. The first run compiles the plugin from source, which
  takes a while; later runs reuse the image.
- **naryo-server**: The core of this quickstart. Configured by
  [`examples/quickstart/application.yaml`](../../examples/quickstart/application.yaml), it
  streams transactions from surfpool's gRPC endpoint, watches Solana program
  `HCe5Um7ThFBzDSyn256EPQvyr6jy6E66ydzZ5hMta3Tq` for a `MintDeployed` Anchor event, and forwards
  matched events to `quickstart-receiver`.
- **quickstart-receiver**: A minimal HTTP server
  ([`examples/quickstart/http_server.go`](../../examples/quickstart/http_server.go)) simulating a
  backend application ready to receive events from naryo-go.

For a detailed look at the configuration, inspect the
[`application.yaml`](../../examples/quickstart/application.yaml) file used in this quickstart. Key
sections include:

- **Node Connection**: Defines how naryo-go connects to the surfpool node: a `GRPC` subscription
  that streams every transaction touching the filters' addresses (here, the watched program),
  filtered by the gRPC server. The node uses `commitment: UNCONFIRMED` because surfpool's gRPC
  streams nothing at `CONFIRMED` or `FINALIZED`; against a real provider, use `CONFIRMED`. See
  [Configuring `interactor-helius-sdk`](../../interactor-helius-sdk/configuration.md) for every
  `GRPC` option.
- **Event Filter**: Specifies how naryo-go identifies and captures the `MintDeployed` event from
  the watched program.
- **Broadcasting Setup**: Configures `quickstart-receiver` as the event destination.

Confirm everything is up:

```bash
docker compose ps
```

`postgres` and `surfpool` should show `healthy`; `naryo-server` and `quickstart-receiver` should
be `running`.

## Step 2: Invoke the Program and Observe Events

### Monitor quickstart-receiver logs

Open a new terminal and observe the events naryo-go sends to your mock backend:

```bash
docker compose logs -f quickstart-receiver
```

### Trigger a `MintDeployed` event and a failed transaction

naryo-go's quickstart doesn't bundle its own transaction sender, so triggering events means sending
real `deploy_mint` instructions to the watched program. The recipe below deploys the program onto
the surfpool instance from Step 1, creates the asset class a `deploy_mint` call needs, and then
calls `deploy_mint` twice with the same salt: the first call succeeds and emits `MintDeployed`, and
the second fails on-chain, giving naryo-go a real revert reason to decode.

```mermaid
flowchart LR
    %% Nodes / Infrastructure
    Surfpool[surfpool: forked Solana node, RPC + Yellowstone gRPC]
    Program[deploy program: asseto-solana-programs]
    NaryoServer[naryo-server: naryo-go]
    Receiver[quickstart-receiver: mock backend]
    Invoke[duplicate-deploy.ts script]

    %% Deployment relationships
    Surfpool -->|hosts| Program

    %% Runtime interactions
    Invoke -->|Invoke deploy_mint twice| Surfpool
    Program -->|Emit MintDeployed event| Surfpool

    %% Event listening
    Surfpool -->|Yellowstone gRPC transaction stream| NaryoServer

    %% Broadcasting
    NaryoServer -->|HTTP POST - contract event and failed transaction| Receiver
```

> **Access note**: the recipe uses [`dlt-ingress`](https://gitlab.com/iobuilders/projects/eng/iob-core/dlt-ingress),
> a private io.builders GitLab repository, and the
> [`asseto-solana-programs`](https://github.com/IoBuilders/asseto-solana-programs) Anchor project.
> It also needs the [Anchor CLI](https://www.anchor-lang.com/docs/installation), the Solana CLI,
> Go and Node.js locally. If you don't have them, skip ahead to the sample output below.
> dlt-ingress is a *dependency of this step only*, not of naryo-go itself: naryo-go doesn't call,
> build, or link against it in any way.

> **Version note**: written against `asseto-solana-programs` commit `1039ed0`, where `deploy_mint`
> derives the mint as a PDA of the deployer and a 32-byte `salt`, and `MintDeployed` carries that
> salt (the example filter's `bytes32` parameter). dlt-ingress's own `deployasset` example doesn't
> pass a salt yet (as of dlt-ingress v3.3.0), so it can't deploy a mint on this version: the
> recipe only uses dlt-ingress to create the asset class, and sends `deploy_mint` with the script
> below.

**1. Deploy the programs.** From a checkout of `asseto-solana-programs`, build every program and
deploy them straight onto the surfpool instance already running from Step 1 (`deploy_mint` calls
into the `access_control`, `transfer_hook` and `factory` programs, so all of them are needed):

```bash
anchor build --arch v0
solana airdrop 1000 $(solana-keygen pubkey ./test-wallet.json) -u http://127.0.0.1:8899
anchor program deploy --provider.cluster http://127.0.0.1:8899 \
  --provider.wallet ./test-wallet.json --no-idl
```

`--arch v0` is needed because surfpool 1.5.0 only runs SBPF v0 programs, and recent Anchor
versions build SBPF v3 by default. If the deployed `deploy` program's address doesn't match
`HCe5Um7ThFBzDSyn256EPQvyr6jy6E66ydzZ5hMta3Tq` (e.g. a fresh keypair was used instead of the
checked-in one), update `contractAddress` (and the transaction filter's `value`) in
`examples/quickstart/application.yaml` to match and run `make example-quickstart` again.

**2. Create an asset class.** `deploy_mint` deploys a mint under a finalized asset class version
of the `factory` program. `dlt-ingress`'s `factorysetupassetclass` example creates one.

Private repository access (once per machine, from `dlt-ingress`'s own README): create a
`~/.netrc` with your GitLab credentials, and set `GOPROXY`'s private-module escape hatch before
running any `go` command against it:

```bash
touch ~/.netrc
# add to ~/.netrc:
#   machine gitlab.com
#   login <username>
#   password <gitlab-token>

export GOPRIVATE=gitlab.com/iobuilders/*
```

In a separate checkout of `dlt-ingress`, start its own dependencies (Postgres on `localhost:5432`
and a [ministack](https://hub.docker.com/r/ministackorg/ministack) AWS/KMS emulator on
`localhost:4566`, matching the defaults in `src/examples/application.yml`), then run the example:

```bash
docker-compose up -d
go run ./src/examples/factorysetupassetclass
```

If those ports are already taken, start them elsewhere (`POSTGRES_PORT=5434 MINISTACK_PORT=4567
docker-compose up -d`) and point the example at them (`ASSETO_DB_PORT=5434
ASSETO_KMS_ENDPOINT=http://localhost:4567`). Its default network URL, `http://127.0.0.1:8899`, is
the surfpool instance from Step 1. It ends by logging the asset class it created, e.g.:

```text
Asset class 1796308422316482000 version 1 finalized, owned by BaNPvTTh4dR8FzeJ5kz3wGi83aGTdND2yLUYRDU4FJ2X
```

Note the asset class id and version (`1`) **your** run logs, for step 4. The id is different on
every run, so the one above won't exist on your chain: `deploy_mint` then fails with
`AccountOwnedByWrongProgram` on `asset_class_version_pda`.

**3. Save the script below *outside* the `asseto-solana-programs` checkout** -- anywhere on your
machine, e.g. `~/duplicate-deploy.ts`. It doesn't touch or depend on `asseto-solana-programs`'s
own source or test files, only its already-built IDL (`target/idl/deploy.json`, produced by
`anchor build` above) and the npm packages the project already has installed. It sends the second
call with `skipPreflight`: a normal send simulates the transaction first and rejects a failing one
client-side, so it would never land on-chain and naryo-go's stream would never see it.

```typescript
// duplicate-deploy.ts -- standalone, no asseto-solana-programs source imports.
//
// Usage: duplicate-deploy.ts <deploy IDL> <asset class config id> <asset class version id>
import * as fs from "fs";
import * as crypto from "crypto";
import * as anchor from "@anchor-lang/core";
import { PublicKey } from "@solana/web3.js";

const DEPLOY_PROGRAM_ID = new PublicKey("HCe5Um7ThFBzDSyn256EPQvyr6jy6E66ydzZ5hMta3Tq");

function deployMint(
  program: anchor.Program,
  deployer: anchor.web3.Keypair,
  salt: number[],
  assetClassConfigId: anchor.BN,
  assetClassVersionId: anchor.BN
) {
  // The IDL declares the seeds of every other account (the mint is a PDA of the
  // deployer and the salt), so .accountsPartial() derives them; only the
  // emit_cpi accounts have to be given.
  const [eventAuthority] = PublicKey.findProgramAddressSync(
    [Buffer.from("__event_authority")],
    DEPLOY_PROGRAM_ID
  );

  return program.methods
    .deployMint({
      decimals: 6,
      name: "DupTest",
      symbol: "DUP",
      uri: "https://example.com/dup.json",
      additionalMetadata: [],
      assetClassConfigId,
      assetClassVersionId,
      salt,
    })
    .accountsPartial({
      payer: deployer.publicKey,
      deployer: deployer.publicKey,
      eventAuthority,
      program: DEPLOY_PROGRAM_ID,
    })
    .signers([deployer]);
}

async function main() {
  const provider = anchor.AnchorProvider.env();
  anchor.setProvider(provider);

  const idl = JSON.parse(fs.readFileSync(process.argv[2], "utf-8"));
  const assetClassConfigId = new anchor.BN(process.argv[3]);
  const assetClassVersionId = new anchor.BN(process.argv[4]);
  const program = new anchor.Program(idl, provider);
  const deployer = provider.wallet.payer;
  // Same salt for both calls: the mint is a PDA of the deployer and the salt,
  // so the second call targets the mint the first one already created.
  const salt = Array.from(crypto.randomBytes(32));

  const first = await deployMint(program, deployer, salt, assetClassConfigId, assetClassVersionId)
    .rpc({ commitment: "confirmed" });
  console.log("first deploy_mint succeeded:", first);

  // Sent with skipPreflight, so the failing call lands on-chain instead of being
  // rejected by the simulation, and confirmed directly (not through .rpc(), whose
  // error for a transaction that failed on-chain loses its signature and logs).
  const tx = await deployMint(program, deployer, salt, assetClassConfigId, assetClassVersionId)
    .transaction();
  const second = await provider.connection.sendTransaction(tx, [deployer], { skipPreflight: true });
  const { value } = await provider.connection.confirmTransaction(second, "confirmed");
  if (value.err) {
    console.log("second deploy_mint failed on-chain (expected):", second, JSON.stringify(value.err));
  } else {
    console.log("second deploy_mint unexpectedly succeeded:", second);
  }
}

main().catch((err) => {
  console.error(err);
  process.exit(1);
});
```

**4. Run it**, still from your `asseto-solana-programs` checkout (so the npm packages it imports
resolve), with the IDL that `anchor build` produced there and the asset class id and version
your step 2 logged:

```bash
ANCHOR_PROVIDER_URL=http://127.0.0.1:8899 ANCHOR_WALLET=./test-wallet.json \
  NODE_OPTIONS='--import tsx' NODE_PATH="$(pwd)/node_modules" \
  npx tsx ~/duplicate-deploy.ts target/idl/deploy.json <asset-class-id> <version>
```

You should see both signatures printed, the second with its on-chain error (the System Program's
`Custom: 0`, decoded by naryo-go below):

```text
first deploy_mint succeeded: PqUGxsRYh254A2QsMrN7nT3QPYSsusfQyn7gQYG3UvtFDFZt3CV6zwce1Qg7cBwj2533vE7tpyngRPbd1hn4Srg
second deploy_mint failed on-chain (expected): 3XoWuswv8MRwaXrPVkrVMELWQywnFvJCWDq1KfUB3HJqqo2CVpvyKGjLKxCV5Tzyi62PZAuo52YyZKrJ9UvxFts2 {"InstructionError":[0,{"Custom":0}]}
```

**5. Watch `quickstart-receiver`'s logs** (`docker compose logs -f quickstart-receiver`, see
above). Within a second or two the first call shows up on `/contract-events` (from an actual run):

```json
{
  "id": "913f0b3b-d71d-5f1a-987c-414bafe228bd",
  "eventName": "MintDeployed",
  "nodeId": "00000000-0000-0000-0000-000000000001",
  "programId": "HCe5Um7ThFBzDSyn256EPQvyr6jy6E66ydzZ5hMta3Tq",
  "signature": "PqUGxsRYh254A2QsMrN7nT3QPYSsusfQyn7gQYG3UvtFDFZt3CV6zwce1Qg7cBwj2533vE7tpyngRPbd1hn4Srg",
  "slot": "477003731",
  "parameters": [
    { "position": 0, "type": "PUBLIC_KEY", "value": "5JPWGvDK6WMcnTMvpBKdMfqn5qURZzzziHtzg9WiJfPX" },
    { "position": 1, "type": "PUBLIC_KEY", "value": "ATKk3Uhe6Wzc6ezuAzgPvgisVTw4f3NSrfdn93HqR28X" },
    { "position": 2, "type": "BYTES_FIXED", "value": "5mye8ObhMwjrrfqD7pM4hOHOuACAlAYcXptGnQuorNc=" },
    { "position": 3, "type": "UINT", "value": "6" },
    { "position": 4, "type": "STRING", "value": "DupTest" },
    { "position": 5, "type": "STRING", "value": "DUP" },
    { "position": 6, "type": "STRING", "value": "https://example.com/dup.json" },
    { "position": 7, "type": "OPTION", "value": null },
    { "position": 8, "type": "UINT", "value": "1796308422316482000" },
    { "position": 9, "type": "UINT", "value": "1" }
  ]
}
```

`signature` here is the Solana transaction signature that carried the event, not the Anchor event
signature used to match it (that's `application.yaml`'s `signature` filter field); `parameters`
are the event's decoded arguments in declaration order (the mint, the deployer, the salt as base64,
and so on), persisted to Postgres and broadcast in the same step.

Every number in a broadcast payload (`slot`, `blockTime`, and the `value` of `INT`, `UINT` and
`FLOAT` parameters, nested ones included) is sent as a decimal string: JSON parsers that read
numbers as IEEE 754 doubles, such as JavaScript's, would silently round a `u64`/`u128` above
2^53. A `FLOAT` that is NaN or infinite is sent as `"NaN"`, `"Infinity"` or `"-Infinity"`.

> The quickstart's `TRANSACTION` filter only matches `FAILED` transactions, so the successful
> `deploy_mint` call only produces a `/contract-events` entry, never `/transactions`.

The second call shows up on `/transactions`, with its revert reason decoded (`DecodedError`, see
[`core/domain/event/solana_transaction_error.go`](../../core/domain/event/solana_transaction_error.go)).
The quickstart's `TRANSACTION` filter (`FAILED` status, scoped to the deploy program by address)
and its `programErrors` example exist to exercise this:

```json
{
  "id": "f2f0c4ba-1bad-5cdb-8a82-2d6fada00e51",
  "nodeId": "00000000-0000-0000-0000-000000000001",
  "signature": "3XoWuswv8MRwaXrPVkrVMELWQywnFvJCWDq1KfUB3HJqqo2CVpvyKGjLKxCV5Tzyi62PZAuo52YyZKrJ9UvxFts2",
  "slot": "477003733",
  "hasError": true,
  "reason": "AccountAlreadyInUse",
  "accounts": [ "..." ],
  "logs": [ "..." ],
  "instructions": [ "..." ]
}
```

Without the `programErrors` entry, `reason` falls back to the generic `"custom program error: 0"`
instead. Note the registry lookup is keyed by the *top-level* instruction's program ID (the one
Anchor-invoked, i.e. `deploy`), not necessarily the program that actually raised the code -- here
code `0` is really the System Program's (the mint the first call created already exists),
surfacing as a CPI failure underneath `deploy_mint`.

### Using a hosted gRPC provider

The local surfpool has no gRPC replay window and sends no slot updates, so naryo-go never records
the slot its stream has reached. After a restart it starts streaming again at the current tip
(transactions sent while it was down aren't recovered), and `/health/status` reports the node's
subscription as `DOWN` (`latest block/slot does not exist`). A provider with a replay window and
slot updates, such as Helius LaserStream, lets naryo-go resume from where it stopped, and a
`backfillRpc` recovers older slots over JSON-RPC. To use one, set the node's endpoint URL and token
(`SOLANA_GRPC_URL`, `SOLANA_GRPC_TOKEN`) to your provider's and its `commitment` to `CONFIRMED`, and
uncomment the node's `backfillRpc` (pointing `SOLANA_RPC_URL` at the provider's JSON-RPC endpoint):
a `CONFIRMED` or `FINALIZED` `GRPC` node fails to load without one. The watched program must also
be deployed on that provider's network. See
[Configuring `interactor-helius-sdk`](../../interactor-helius-sdk/configuration.md) for gap
recovery and `backfillRpc`.

## Step 3: Tear Down

```bash
make compose-down
```

Tears down every service regardless of Compose profile (the quickstart receiver included) along
with the Postgres data volume.

## Conclusion & Next Steps

Congratulations! You've successfully deployed naryo-go and seen it capture and broadcast a
Solana contract event.

Ready for more?

- **[Explore the Documentation](../../README.md)**: Dive deeper into naryo-go's architecture and
  concepts.
- **[Architecture](../architecture.md)**: Understand naryo-go's layers and functional data flow.
- **[Getting Started](../getting_started.md)**: Learn the other ways to run naryo-go.
