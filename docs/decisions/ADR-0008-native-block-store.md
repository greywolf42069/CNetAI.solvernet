# ADR-0008: Native Block Store and Verifiable Private Data

- Status: Proposed
- Date: 2026-12-06
- Depends on: ADR-0007
- Scope: canonical history storage, immutable objects, private payloads, evidence retention, expiring chain instances

## Decision summary

Design a SolverNet-native block store around **immutable, content-addressed objects** and a small authenticated index. Keep canonical history, execution state, private payloads, disclosure policy, availability evidence, and chain-instance lifecycle as distinct object classes.

The store is a persistence and retrieval layer. It does not decide consensus finality, prove execution correctness, grant disclosure authority, or guarantee that a remote party retains data. Those properties require separate evidence and protocol rules.

This ADR is a proposed architecture, not an implemented storage engine or a security claim.

## Why a native store

SolverNet needs to preserve canonical history while execution profiles and mini-chain lifetimes evolve. A general key/value database can be an implementation backend, but it must not define protocol semantics. The on-disk format and API should remain portable across backends and implementations.

The store should support:
- long-lived canonical headers and checkpoints;
- replaceable execution profiles and versioned state snapshots;
- immutable transaction, receipt, witness, and evidence objects;
- encrypted private payloads with independent key lifetimes;
- selective disclosure without rewriting the original object;
- short-lived chain instances whose commitments remain independently verifiable;
- recovery and audit without requiring the original execution process to remain alive.

## Object model

All objects have a versioned type, canonical encoding, and domain-separated identifier. Identifiers commit to encoded bytes, not to a backend key or mutable database location.

### 1. Canonical record objects

A canonical record binds at minimum:
- network/chain identity and sequence height;
- parent record identifier;
- protocol epoch and execution-profile digest;
- transaction/data commitment;
- resulting state commitment;
- evidence-bundle reference or digest;
- transition-manifest reference when the epoch changes.

Records are immutable. A record's existence in storage is not proof that consensus accepted it. Acceptance/finality evidence must be independently verifiable and attached through a separate checkpoint/finality object.

### 2. Payload objects

Payloads are immutable byte sequences. Large payloads may be chunked; the parent manifest commits to chunk order, lengths, and hashes. Chunking must be canonical and bounded to prevent ambiguous reconstruction and allocation attacks.

Public and private payloads use the same object lifecycle but different access policy. Private payload bytes are encrypted before entering untrusted storage. The storage backend never receives plaintext keys as part of its ordinary read/write API.

### 3. State and index objects

State snapshots, state-delta segments, authenticated trie nodes, and secondary indexes are distinct typed objects. A state commitment must specify its hash suite, state schema, execution profile, and namespace. A backend index is an optimization only: rebuilding it from committed objects must yield the same logical result.

Never treat an uncommitted mutable index as canonical state. Reads used by consensus-critical execution must be checked against the active authenticated root or a verified snapshot lineage.

### 4. Private namespace objects

Every private namespace has:
- a chain/instance scope;
- a namespace identifier;
- a key-epoch identifier;
- an encryption-suite identifier;
- an encrypted payload manifest;
- an explicit disclosure/access policy reference.

Encryption protects confidentiality only. It does not establish who authored data, whether execution was valid, whether ciphertext is available, or whether metadata is private. Those are separate properties.

Keys are managed outside the generic block store. The store accepts ciphertext and opaque key-epoch references; it must not silently retain plaintext keys in indexes, logs, snapshots, or crash dumps.

### 5. Evidence objects

Evidence bundles may contain:
- finality certificates or checkpoint attestations;
- execution validity proofs or deterministic replay references;
- data-availability receipts;
- migration validation results;
- selective-disclosure proofs;
- retention/availability commitments;
- audit and dispute artifacts.

Each evidence type declares exactly what proposition it supports, the verifier/version required, and the data dependencies needed for verification. A digest alone is not evidence that the referenced proposition is true.

## Identifier and encoding rules

- Object identifiers are domain-separated hashes over canonical encoded bytes.
- Every encoding begins with an unambiguous magic/type/version domain.
- Integers use fixed-width unsigned big-endian fields unless a future version explicitly specifies another canonical form.
- Variable-length fields use bounded, canonical length prefixes.
- Unknown critical types, versions, flags, or hash suites fail closed.
- Decoders reject truncated input, trailing bytes, non-canonical encodings, overflow, oversized lengths, duplicate map keys, and invalid references.
- Hash-suite changes require a versioned migration/transition; identifiers from different suites are never silently compared.
- A format version is immutable once published. New semantics require a new version, not reinterpretation of old bytes.

See `docs/research/native-block-store-format-v1.md` for the initial wire-format proposal and unresolved choices.

## Storage API boundaries

The first API should be deliberately small:

- `PutObject(type, canonicalBytes) -> ObjectID`: validate envelope and content hash; write immutably; reject same ID with different bytes.
- `GetObject(ObjectID) -> canonicalBytes`: return bytes only; caller verifies type, version, hash, and authorization.
- `HasObject(ObjectID) -> bool`: local presence only, never an availability guarantee.
- `PutIndex(namespace, key, ObjectID)` / `GetIndex(...)`: rebuildable local acceleration, not consensus truth.
- `CommitCheckpoint(checkpoint)`: atomically publish a verified local head pointer only after object durability and validation succeed.
- `OpenSnapshot(checkpointID)`: expose a read-only snapshot tied to an explicit checkpoint and schema.
- `VerifyObject(ObjectID, verifierVersion)`: dispatch to a typed verifier; do not collapse all verification into a generic "valid" boolean.

The backend must provide atomic publication of the checkpoint/head pointer and crash-safe durability semantics. The exact durability contract must be explicit (for example, fsync policy and directory metadata behavior) and tested on each supported backend.

## Atomicity and recovery

A block commit is staged:
1. encode and validate all referenced objects;
2. write immutable objects and required manifests;
3. flush object data according to the configured durability contract;
4. verify all references resolve locally;
5. atomically publish the new checkpoint/head pointer;
6. flush the pointer and containing metadata;
7. report success.

A crash before step 5 leaves unreachable objects that can be garbage-collected later. A crash after step 5 must recover the committed head and every object it references. Recovery must never synthesize missing data or advance a head over an incomplete object graph.

Garbage collection is mark-and-sweep from retained canonical checkpoints, active instance manifests, pinned audit roots, and explicit retention leases. It must not delete objects still referenced by an unexpired instance or unresolved dispute.

## Expiring and explodable chain instances

A mini-chain instance is represented by a signed/committed lifecycle manifest. Its deterministic identity is derived from a parent namespace, creator scope, salt, and canonical configuration digest. This is CREATE2-style identity derivation, not a claim that EVM CREATE2 deploys a chain.

The manifest commits to:
- instance ID and parent checkpoint;
- execution profile and state schema;
- permitted transaction domain and asset-use policy;
- activation condition;
- expiry condition (height, time, usage, predicate, or hybrid);
- finalization grace period;
- final checkpoint and evidence-publication deadline;
- payload-retention and key-epoch policy;
- proof/commitment retention and dispute window;
- availability obligations and failure outcome.

Lifecycle states are monotonic:
`CREATED -> ACTIVE -> EXPIRED -> FINALIZING -> RETIRED`
with explicit terminal/error outcomes such as `ABORTED`, `DISPUTED`, and `EVIDENCE_INCOMPLETE`.

Expiry closes the authorized transaction domain; it does not erase canonical commitments. Payload deletion, key destruction, evidence retention, and proof availability are separate policy decisions. A chain cannot claim successful retirement if required finalization evidence is missing: it enters `EVIDENCE_INCOMPLETE` or `DISPUTED`.

Height-based expiry is the preferred first implementation because it can be tied to an authenticated sequence. Wall-clock expiry requires an explicit trusted-time model and tolerance rules. Operators must not extend expiry unilaterally.

## Privacy and disclosure model

The design distinguishes:
- confidentiality of payload contents;
- integrity of stored bytes;
- authenticity of authorship;
- validity of execution;
- authorization to read or disclose;
- availability and retention;
- privacy of metadata and access patterns.

Selective disclosure produces a proof or signed disclosure package tied to the original object commitment. It does not mutate the committed source object. Disclosure policy must state whether proof metadata itself can reveal chain membership, timing, counterparties, size, or access patterns.

Cryptographic erasure is only a claim about key destruction under a specified key-management model. It does not erase plaintext copies, backups, recipient disclosures, memory dumps, or derived data. The protocol must not promise universal deletion.

## Threat model

Assume malicious storage operators, malicious chain creators, compromised application processes, corrupted disks, partial writes, replayed objects, hash/type confusion, oversized lengths, malformed manifests, key compromise, unauthorized disclosure, stale indexes, equivocation, unavailable ciphertext, and colluding mini-chain operators.

Required tests include:
- same object ID with different bytes;
- object substitution across type, chain, namespace, epoch, or hash suite;
- truncated, trailing, overlong, and non-canonical encodings;
- integer overflow and allocation bombs;
- interrupted writes at every commit stage;
- recovery with missing child objects or corrupt head pointers;
- stale/reordered index entries;
- GC against active, expired-but-not-finalized, disputed, and retired instances;
- expiry boundary races and attempted unilateral extension;
- replay of instance manifests under another parent or creator scope;
- ciphertext retention after key expiry and key retention after payload expiry;
- disclosure proof for a subset that leaks more metadata than policy allows;
- backend corruption and cross-platform deterministic decoding.

## Non-goals

This ADR does not select a production cipher, KDF, signature scheme, ZK system, consensus protocol, DA network, key custody model, or distributed storage market. It does not claim that encryption alone provides privacy, that a hash proves execution, or that local object presence proves network availability.

## Consequences and gates

The format and API can be implemented independently of any particular database. Immutable objects simplify audit, replication, deduplication, and crash recovery, but require explicit versioning, garbage collection, and retention policy.

Before implementation is considered stable:
1. freeze a small canonical envelope and decoder limits;
2. implement round-trip and negative test vectors;
3. implement an append-only local object store with crash injection;
4. independently review the commit/recovery and garbage-collection model;
5. add encryption only after the key lifecycle and threat model are reviewed;
6. benchmark disk amplification, write amplification, lookup latency, memory, and recovery time on documented hardware.
