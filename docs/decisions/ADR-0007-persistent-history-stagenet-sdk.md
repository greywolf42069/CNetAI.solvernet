# ADR-0007: Persistent Canonical History and Replaceable Stagenet Execution

- Status: Proposed
- Date: 2026-12-06
- Decision owners: SolverNet maintainers
- Scope: network identity, canonical history, experimental execution, lightweight chain SDK
- Supersedes: none

## Context

SolverNet needs a durable network identity and an always-running experimental environment without freezing the execution design prematurely. The project should be able to change its VM, transaction model, cryptographic suites, consensus experiments, and node implementation while preserving an auditable record of what was accepted, under which rules, and how later state was derived.

The developer experience should resemble the useful part of the Cosmos SDK model: a small Go SDK, explicit modules and interfaces, reproducible chain configuration, and a one-command local chain. It must not inherit a heavyweight dependency graph or make a local demo look like a production network.

The ecosystem direction is one canonical SOLVER asset shared by the SolverNet ecosystem. Experimental mini-chains should consume that asset through an explicit, auditable asset interface. They must not mint unbacked representations or silently create additional canonical supply.

## Proposal

Adopt a two-plane architecture:

1. **Canonical history plane** — stable network identity, canonical sequence of accepted records, authenticated checkpoints, protocol-version manifests, and the canonical SOLVER asset ledger.
2. **Execution plane** — replaceable state-transition implementations and experimental chain profiles. Stagenet is the continuously running experimental profile; it may change substantially between explicitly versioned epochs.

The canonical history plane records which execution profile and transition rules produced each accepted state commitment. It does not assert that state roots produced by different execution profiles are interchangeable.

### 1. Canonical history is durable; execution is versioned

- Every canonical record identifies its parent, height/sequence, protocol epoch, execution-profile digest, transaction/data commitment, resulting state commitment, and required validation evidence.
- A canonical head is a pointer to the latest accepted record under the active protocol rules, not a mutable database row whose meaning can silently change.
- History is append-only. Reorganizations, if permitted by the selected consensus, are explicit protocol events with bounded and verifiable semantics; no implementation may rewrite history invisibly.
- State roots are domain-separated by chain ID, protocol epoch, execution-profile digest, and state schema version.
- A runtime upgrade that changes state semantics creates a new epoch and an explicit transition record. The transition must bind the old checkpoint, migration program/digest, new checkpoint, and validation evidence.
- If a migration cannot be proven correct or independently validated, the new runtime starts an experimental branch from a named checkpoint. It does not inherit canonical status by assertion.
- Preserve old execution artifacts and deterministic replay fixtures for every epoch that is claimed to be reproducible.

### 2. Stagenet is the living experimental network

- Stagenet remains continuously available as the primary public research environment until a separate production design is explicitly approved.
- Stagenet may change VM, transaction encoding, module composition, cryptographic providers, consensus parameters, and fee policy across versioned epochs.
- Breaking changes are allowed, but never silently: publish a migration/branch manifest, compatibility notes, test vectors, and a rollback or recovery procedure.
- A stagenet checkpoint is not automatically a production checkpoint. No production launch, asset migration, or irreversible cutover is implied by stagenet operation.
- Maintain named experimental branches where incompatible designs need parallel evaluation. Do not force unrelated experiments into one purportedly canonical state lineage.

### 3. One canonical SOLVER asset

- There is one canonical SOLVER asset and one authoritative supply ledger.
- The asset's canonical issuance, burns, and balances are defined by the canonical asset ledger, not by arbitrary mini-chain state.
- A mini-chain may use SOLVER through one of two explicitly selected modes:
  - **Canonical-ledger mode:** transactions reference canonical asset balances/allowances and settle against the canonical ledger.
  - **Escrowed representation mode:** canonical SOLVER is locked by an audited custody/bridge mechanism and a corresponding representation is issued on the mini-chain. Every representation must be fully collateralized, supply-reconciled, and redeemable under specified failure rules.
- No mini-chain may mint a representation based only on a message, RPC response, or operator assertion. Cross-chain messages require authenticated finality proofs or a separately specified trust model.
- Experimental stagenet balances use a clearly labeled non-monetary test mode unless they are backed by a separately reviewed and explicitly authorized asset mechanism. Test balances must never be confused with canonical SOLVER.
- Token issuance, distribution, fees, and any public sale are outside this ADR and require separate economic, security, and legal review.

### 4. Lightweight, modular Go SDK

The first SDK implementation language is Go, matching the repository's current tooling and allowing a small static binary with no mandatory external database or container runtime for local development.

The SDK should expose narrow interfaces rather than one monolithic framework:

- \`Application\`: deterministic state transition and application lifecycle.
- \`Module\`: independently versioned state machine with declared dependencies and migration hooks.
- \`Store\`: namespaced, versioned state access with deterministic iteration and snapshot/checkpoint support.
- \`Consensus\`: proposal, validation, commit, and finality boundary; replaceable behind an interface.
- \`ExecutionProfile\`: VM/runtime, transaction decoder, gas/fee rules, and state schema identity.
- \`History\`: append-only record and checkpoint persistence.
- \`AssetView\`: read/authorization/settlement interface to the one canonical SOLVER ledger.
- \`Node\`: lifecycle, networking, sync, health, and operator configuration.

The interfaces are architectural boundaries, not permission to hide consensus assumptions. Every implementation must document determinism, trust assumptions, failure behavior, and validation requirements.

### 5. One-command chain creation

The intended developer experience is:

\`\`\`sh
solvernet init my-chain --profile stagenet
cd my-chain
solvernet start
\`\`\`

The command is illustrative; CLI syntax is not frozen by this ADR.

Default local mode should:
- run a single local validator/node with deterministic development keys;
- use an embedded lightweight store and local genesis;
- expose a local RPC/API endpoint and useful structured logs;
- require no Docker, Kubernetes, external database, or hosted service;
- clearly identify itself as local development, not a public or production network.

A separate explicit command/configuration is required for multi-node simulation or public-network participation. Production mode must never be inferred from a local-development command.

### 6. Minimal runtime and resource budget

The SDK is not considered lightweight merely because it has few packages. Establish reproducible baseline measurements for:
- clean build time and binary size;
- idle RSS and CPU;
- disk use for genesis, state, and history;
- startup and first-block latency;
- steady-state block execution and sync throughput;
- dependency count, transitive modules, and native system requirements.

Set numeric budgets only after a working baseline exists on documented reference hardware. Do not invent performance claims before measurement.

## Invariants

1. **Truth over latency or convenience:** no state, finality, asset backing, or execution result is represented as verified without the corresponding evidence.
2. **History is not state:** retaining canonical history does not imply that a new runtime has the same state or semantics.
3. **No silent migration:** every incompatible change is versioned, attributable, and replayable or explicitly marked non-replayable.
4. **No unbacked asset representations:** one canonical supply ledger; all remote representations have explicit collateral and redemption rules.
5. **Deterministic execution:** consensus-critical application logic cannot depend on wall-clock time, ambient randomness, network calls, nondeterministic map iteration, or host-specific behavior.
6. **Fail closed:** missing proofs, unknown protocol epochs, incompatible state schemas, invalid migration evidence, or asset reconciliation failures stop acceptance.
7. **Experimental is not production:** stagenet and demo chains make no production-readiness claim.
8. **No premature consensus selection:** this ADR defines an interface boundary, not a choice of BFT algorithm, validator economics, or final consensus protocol.

## Threat model and adversarial questions

Assume malicious validators/operators, colluding mini-chain operators, equivocation, delayed/replayed messages, compromised RPC endpoints, corrupted snapshots, malicious migration code, dependency compromise, state-root confusion, replay across chains/epochs, bridge compromise, and resource-exhaustion attacks.

Required adversarial tests include:
- replay a valid transition under a different chain ID, epoch, profile digest, or state schema;
- attempt to advance canonical head without required finality/validation evidence;
- supply conflicting checkpoints or equivocate about parent history;
- migrate state with omitted, reordered, duplicated, or adversarially crafted records;
- load an old snapshot under a new schema without an explicit migration;
- mint mini-chain SOLVER without canonical lock evidence;
- redeem more SOLVER than the canonical escrow balance;
- replay or reorder cross-chain asset messages;
- cause a module to read/write another module's namespace without declared authority;
- produce divergent execution across architectures or Go versions;
- exhaust memory/disk/network resources using malformed transactions, state growth, or peer behavior.

## Alternatives considered

### Freeze the full runtime before running a public network

Rejected for the research phase. It would couple experimentation to premature production decisions and slow architecture discovery.

### Rewrite the canonical chain whenever the execution design changes

Rejected. It destroys historical meaning and makes it difficult to distinguish real protocol evolution from rewritten history.

### Treat stagenet as disposable and reset its database for every experiment

Rejected as the default. It discards valuable continuity and makes long-running operational evidence difficult to compare. Explicit experimental branches and versioned epochs are preferred.

### Use a full general-purpose chain framework immediately

Deferred. Cosmos SDK is a useful reference for modularity and developer ergonomics, but SolverNet should first measure the minimum required architecture and avoid inheriting unnecessary runtime weight or dependency complexity.

### Give every mini-chain its own native asset

Rejected as the default ecosystem model. It fragments the economic layer and weakens the premise of one shared canonical asset. A separate asset requires a distinct ADR and explicit justification.

## Consequences

Positive:
- The execution design can evolve without erasing the network's audit history.
- Developers get a repeatable local-chain workflow.
- Mini-chains share a coherent asset interface.
- Runtime, storage, consensus, and modules can be tested independently.
- Public experiments can be retired without pretending their history never existed.

Costs and unresolved work:
- Canonical history and execution state require separate data models and explicit bindings.
- Epoch transitions and migrations become security-critical protocol operations.
- Cross-chain asset use requires authenticated proofs, custody design, and failure handling.
- A small SDK still needs careful determinism, storage, networking, and resource-limit engineering.
- Consensus and finality remain open research decisions.

## Implementation sequence

1. Define canonical record, checkpoint, epoch manifest, and execution-profile schemas.
2. Build a deterministic single-process history/state prototype with hash-linked records and versioned state roots.
3. Add an execution-profile registry and a migration/branch manifest; test incompatible runtime transitions.
4. Define minimal Go SDK interfaces and a no-network local chain runner.
5. Implement one example module and a deterministic transaction pipeline.
6. Add node-to-node transport only after the local state machine and replay model are proven.
7. Add canonical SOLVER asset interfaces after the authoritative ledger and trust model are separately specified.
8. Measure resource usage and reduce dependencies based on actual profiles.
9. Obtain independent adversarial review before describing any multi-node network or asset bridge as secure.

## Acceptance criteria for implementation

- The same fixture produces byte-identical canonical record and state commitments across repeated runs.
- A changed execution-profile digest cannot be mistaken for the previous profile.
- An incompatible runtime change cannot advance the canonical head without an explicit validated epoch transition.
- An experimental branch can be created from a named checkpoint without mutating its parent history.
- The local SDK can initialize and run a minimal chain without Docker or an external database.
- Mini-chain asset tests reject unbacked minting, replay, over-redemption, and supply mismatch.
- Resource claims are backed by reproducible benchmark artifacts.
- Documentation clearly separates implemented behavior, proposed interfaces, and unresolved research.
