# Research Note: CREATE2-Style Explodable Chains

- Status: Research pile / concept only
- Date: 2026-12-06
- Related: ADR-0007 (persistent canonical history and replaceable stagenet execution)
- No implementation or security claim is implied by this note.

## Label

**CREATE2-style explodable chains with native expiration.**

A deliberately memeable label for a serious research direction: instantiate short-lived, isolated execution environments with deterministic identities and explicit configuration commitments; let them execute private workloads; then retire them while retaining independently verifiable evidence.

The analogy is to EVM CREATE2: a deployment can have a predictable address derived from deployment inputs. Here, the analogous idea is a predictable chain/instance identifier derived from a parent namespace, salt, and committed configuration. CREATE2 itself does not deploy chains or supply their security.

## Core concept

A chain instance should be cheap to create, isolated while active, and safe to retire. Its execution environment may be disposable; its commitments and evidence must not be silently disposable.

Potential lifecycle:

1. **Derive identity:** compute an instance ID from a domain-separated hash of parent namespace, creator scope, salt, and canonical configuration digest.
2. **Instantiate:** load a pinned execution profile, state schema, policy, cryptographic suite, and resource limits.
3. **Execute privately:** process transactions in an isolated namespace. Sensitive payloads remain encrypted or locally controlled under the selected privacy model.
4. **Commit:** produce authenticated state/data commitments, ordered transition records, and proofs required by the declared verification policy.
5. **Disclose selectively:** reveal only the data or proofs needed to establish a specified claim.
6. **Expire:** stop accepting new work at a deterministic, precommitted expiry condition.
7. **Finalize:** allow a bounded finalization window to publish the terminal commitment and required evidence.
8. **Retire / explode:** stop the execution environment and revoke or expire its operational capabilities. Retain the evidence package and commitments; encrypted payload retention follows its own policy.
9. **Verify later:** an independent verifier checks instance identity, configuration, parent checkpoint, transition evidence, expiry, and final claims without trusting the retired operator.

## Expiration is a protocol property

Expiration must be committed at creation and enforced by the execution/authorization boundary, not left to an operator's discretion.

Candidate expiration modes:

- **Height expiry:** instance stops accepting transactions after a specified canonical height or number of instance-local transitions.
- **Time expiry:** instance stops accepting transactions after a timestamp, but only if the chosen time source and its manipulation bounds are explicit.
- **Usage expiry:** instance stops after a committed transaction count, resource budget, or workload quota.
- **Condition expiry:** instance expires when a predeclared event or policy condition is met.
- **Hybrid expiry:** earliest of a hard maximum lifetime and one or more configured limits.

A configuration may include:
- creation checkpoint;
- not-before activation boundary;
- expiry timestamp or height;
- maximum transition count / resource budget;
- finalization grace period;
- evidence publication deadline;
- verification retention policy;
- payload retention policy;
- key rotation, revocation, or cryptographic erasure policy.

These fields need canonical encoding, versioning, and domain-separated commitments. Expiry must not be mutable without an authorized, auditable policy transition.

### Lifecycle state machine

CREATED -> ACTIVE -> EXPIRED -> FINALIZING -> RETIRED

Exceptional states may include ABORTED, DISPUTED, or EVIDENCE_INCOMPLETE. Their semantics must be explicit.

- **ACTIVE:** valid transactions may be accepted under the pinned execution profile.
- **EXPIRED:** no new transaction may be accepted. Existing accepted work may still require deterministic completion or cancellation semantics.
- **FINALIZING:** terminal state commitment, execution evidence, and required availability receipts are being assembled.
- **RETIRED:** execution capability is revoked; the evidence package remains independently verifiable.
- **EVIDENCE_INCOMPLETE:** expiry occurred but required terminal evidence was not produced. Never silently label this successful retirement.

## Expiration does not erase evidence

Keep separate policies for:
1. execution lifetime;
2. transaction submission lifetime;
3. private payload retention;
4. encryption-key lifetime;
5. proof and commitment retention;
6. data-availability obligations;
7. audit and dispute windows.

The execution process can expire while commitments remain verifiable indefinitely. Private data can have a shorter or longer retention policy, but destroying keys may make later replay or dispute resolution impossible. Cryptographic erasure is not a substitute for specifying who is entitled to destroy keys and when.

## Why this could matter

- Private applications could get isolated execution without operating a permanent general-purpose chain.
- A workload could use a bespoke VM, module set, policy, or cryptographic profile without changing canonical network execution rules.
- Public verification could rely on commitments and proofs rather than raw private transaction contents.
- Short-lived chains could serve a task, organization, session, game, market, or bounded computation and then retire.
- A persistent canonical history layer could anchor instance creation and final evidence while execution remains replaceable.
- Expiry bounds resource consumption and reduces the lifetime of exposed operational surfaces, if cleanup and key policies are correctly implemented.

## Deterministic identity sketch

instance_id = H("SOLVERNET/EXPLODABLE-CHAIN/V1" || parent_namespace || creator_scope || salt || config_digest)

The canonical configuration digest includes the expiry policy and all consensus-critical parameters. The encoding, field lengths, normalization, hash suite, and upgrade behavior must be specified before implementation. The identifier is not authorization.

## Privacy and verification are separate dimensions

- **Confidentiality:** who can read payloads and state.
- **Integrity:** whether data or state has changed.
- **Authenticity:** who authorized or produced a commitment.
- **Execution validity:** whether a claimed transition followed specified rules.
- **Availability:** whether required data remains retrievable.
- **Finality / ordering:** whether history is accepted under a defined consensus or trust model.
- **Metadata privacy:** whether observers can infer participants, timing, sizes, relationships, or activity patterns.

Encryption alone does not prove correct execution. A commitment alone does not prove data availability. A zero-knowledge proof establishes only a specified statement under its circuit and cryptographic assumptions. It does not automatically hide metadata or guarantee availability.

## Research questions

1. Is an instance a process, state machine, consensus domain, validator set, or independently ordered chain? These have different costs and security assumptions.
2. Can the first useful version be a single-operator or threshold-operated execution capsule with verifiable commitments, rather than claiming independent consensus?
3. Which data is public, encrypted, selectively disclosed, locally retained, replicated, or intentionally destroyed?
4. What evidence package is sufficient: transaction commitments, state roots, execution proofs, data-availability certificates, signed attestations, replay artifacts, or combinations?
5. How are identity, parent checkpoint, profile, schema, policy, expiry, and proof-system version bound into every commitment?
6. What is the key lifecycle? Who can decrypt, rotate, revoke, recover, or destroy keys?
7. How do we address metadata leakage, traffic analysis, timing correlation, state-size leakage, and participant graph inference?
8. What does "explode" mean operationally: process shutdown, validator-set dissolution, capability revocation, key destruction, data deletion, or runtime retirement? These must not be conflated.
9. What happens if the operator disappears before finalization? How can verifiers distinguish successful expiry from incomplete evidence?
10. Can an instance's expiry be enforced without trusting its operator's wall clock?
11. What happens to in-flight transactions at expiry: reject, complete, or deterministically cancel?
12. Can an expiry be extended, and if so, who authorizes it and how is the extension committed?
13. How are delayed messages, replay, and finalization races handled at the expiry boundary?
14. How can the instance be prevented from claiming canonical SOLVER balances or minting unbacked representations?

## Threat model

Assume malicious creators and operators, compromised hosts, colluding participants, malicious configuration, equivocation, replay, rollback, corrupted snapshots, unavailable data, key theft, traffic analysis, proof-verifier bugs, malicious upgrades, expiry manipulation, clock skew, delayed messages, and resource exhaustion.

Adversarial cases:
- same salt with different creators, parent namespaces, or configurations;
- cross-instance and cross-epoch replay;
- a transaction submitted immediately before expiry but delivered after it;
- an operator accepting transactions after expiry;
- conflicting terminal commitments;
- fabricated final commitments after incomplete execution;
- withheld private data after operator retirement;
- key destruction before required verification or recovery;
- expiry extension without authorization;
- unavailable time source or manipulated clock;
- proof or data publication just after the deadline;
- attempts to mint or redeem more canonical SOLVER than authorized.

## Relationship to SolverNet architecture

This research direction fits the persistent-history / replaceable-execution model:

- canonical history records instance creation, configuration, expiry policy, and terminal evidence commitments;
- an instance runs a pinned, isolated execution profile;
- its local state and payloads may be private;
- expiry terminates execution but does not rewrite or erase canonical history;
- mini-chain asset use remains subject to the canonical SOLVER ledger and separately reviewed settlement mechanism.

## Research sequence

1. Specify canonical instance configuration and deterministic identity encoding.
2. Define the lifecycle state machine and expiry boundary semantics.
3. Prototype a local in-memory instance with height-based expiry and explicit finalization.
4. Test replay, late delivery, conflicting terminal records, and unauthorized extension.
5. Add encrypted payload storage and separate evidence retention policies.
6. Evaluate proof systems and data availability only against concrete privacy and verification requirements.
7. Benchmark instance creation, execution, finalization, and retirement costs.
8. Obtain independent adversarial review before making privacy, finality, or security claims.

**Research thesis:** execution environments can be ephemeral; identity, commitments, and verifiable evidence can outlive them.
