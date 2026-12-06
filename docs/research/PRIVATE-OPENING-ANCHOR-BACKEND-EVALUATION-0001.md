# Private opening generation-anchor backend evaluation 0001

**Status:** open research; no production backend selected.

## Decision to make

The generation anchor is the anti-rollback authority for private-opening records. It must not share the same rollback domain as the encrypted object store. The current Go interface requires durable, linearizable per-record compare-and-swap (CAS), authenticated callers, and independent rollback resistance. The in-memory fake and local file store do not satisfy this production trust boundary.

This evaluation separates three properties that are often incorrectly conflated:

1. **Atomicity / concurrency:** competing writers cannot both advance from the same prior generation.
2. **Durability:** a successful acknowledgement survives the failures covered by the provider's documented commit guarantee.
3. **Freshness / anti-rollback:** restoring an old database, snapshot, or backup cannot make an old generation authoritative.

A backend can satisfy the first two and still fail the third.

## Candidate comparison

| Candidate | Linearizable per-record CAS | Durable acknowledgement | Independent rollback resistance | Main limitation |
|---|---|---|---|---|
| Local file or SQLite database | Possible with locking/transactions | Depends on sync and journal settings | No, if the whole storage domain can be restored | Same-domain snapshot rollback |
| Remote transactional database | Yes, with a correctly designed transaction and unique/CAS constraints | Yes, with synchronous WAL flush and an appropriate replication policy | Not by itself | Restoring the database and its backups can roll back state |
| Append-only Merkle transparency log | Append-only order and inclusion/consistency proofs; per-record CAS needs an additional index/transactional gate | Depends on log's durable commit contract | Detects rollback/forks only when clients or independent witnesses retain/check checkpoints | A single log can present inconsistent views; metadata leakage |
| TPM NV monotonic counter | Monotonic counter primitive | Hardware-defined | Local hardware anti-rollback for counter state | Not a distributed per-record database; device-bound, operationally constrained |
| KMS key version / key rotation | Not a per-record CAS primitive | Provider-specific | Does not by itself anchor record generations | Key lifecycle is not record-state freshness |

### 1. Local file or SQLite

Useful for encrypted-object persistence and crash-recovery prototypes. Not acceptable as the sole anti-rollback authority when an attacker can restore a complete old snapshot. An in-file generation counter or local database sequence is restored with the snapshot.

### 2. Remote transactional database

A remote database can implement per-record CAS in a transaction. PostgreSQL SERIALIZABLE transactions guarantee a serial order for successfully committed transactions, with serialization failures requiring retry. Its synchronous WAL modes can wait for local or synchronous-standby durable flush before returning success. Those properties are useful for atomicity and durability, but neither prevents an operator or attacker from restoring the entire database cluster and its backups to an older point.

Any candidate deployment must specify:
- a single authoritative write path and per-record unique key;
- CAS on (record_key, generation, digest, deleted) in one transaction;
- durable commit settings and the exact synchronous replica quorum;
- independent backup and administrator domains;
- restore procedure that cannot silently reset the freshness authority;
- authenticated service identity, authorization, audit, and key separation.

### 3. Append-only Merkle log with witnesses

RFC 9162 defines Merkle inclusion proofs, consistency proofs, and signed tree heads. These provide efficient evidence that a later tree extends an earlier tree. RFC 9162 also explicitly notes that a misbehaving log can show different, inconsistent views to different clients. Therefore a log signature alone is not enough.

A viable design would require:
- an append-only log of anchor transitions;
- a transactional per-record current-state index that rejects stale CAS;
- signed checkpoints with monotonically increasing tree size;
- independent witnesses that retain prior checkpoints, verify consistency, and co-sign only monotonically advancing checkpoints;
- clients or a trusted verifier that pin the highest accepted witness checkpoint;
- a freshness policy for clients that have been offline and therefore have not pinned recent checkpoints.

Privacy needs special treatment. Do not publish raw RecordID, owner ID, tenant ID, or application metadata. Candidate leaves should use a domain-separated keyed pseudonym for the record identity and bind generation, digest, and tombstone state. Even pseudonymous leaves reveal update timing and frequency. A batched Merkle root can reduce per-record disclosure, but then proof availability and update latency need a separate design. A public third-party CT log is not automatically appropriate for private opening metadata.

### 4. TPM NV monotonic counter

The TCG TPM 2.0 architecture defines NV counter indexes that can only be modified by increment and are designed not to return to a lower value if an index is deleted and recreated under the same name. This is a genuine hardware monotonic primitive, but it is not a distributed per-record CAS service. A global counter could anchor periodic roots or checkpoints on one host, but failover, multi-host coordination, device replacement, backup recovery, and availability become difficult. Do not assume it provides a portable fleet-wide monotonic database.

### 5. KMS key versioning

KEK rotation and key-version metadata are important for cryptographic custody, but they do not establish that a particular record generation is the latest. A wrapped DEK can remain valid while its enclosing record is rolled back. KMS key lifecycle must remain separate from the generation-anchor protocol.

## Candidate architecture for further evaluation

The strongest candidate worth prototyping is a **remote transactional anchor service plus an independently witnessed append-only checkpoint log**:

1. The encrypted object store persists the immutable content-addressed StoredOpening.
2. The anchor service performs per-record CAS in a serializable transaction and commits the new generation/digest/tombstone.
3. The service appends a domain-separated transition commitment to an append-only Merkle log.
4. Independent witnesses verify tree consistency against checkpoints they already retain and co-sign only monotonically advancing checkpoints.
5. The service returns a signed receipt binding record pseudonym, generation, object digest, tombstone state, transaction identifier, and checkpoint reference.
6. A reader verifies the service receipt, log inclusion/consistency, witness quorum, expected context, and AEAD authentication. If the required checkpoint freshness or witness quorum is unavailable, it fails closed.

This is a research candidate, not an accepted design. The transaction that updates the database and appends the log entry needs explicit crash/retry semantics; a transactional outbox or equivalent may be needed. A log entry missing after a database commit, or a log entry present for a database transaction that later aborts, must be detectable and reconciled. Witness independence must be real: separate credentials, administration, backup, and failure domains.

## Required threat model questions

- Can the object-store operator also administer the anchor database?
- Can the database operator restore backups or point-in-time recovery?
- Can an attacker compromise one witness, a quorum, the anchor API, or the signing key?
- How many independent witnesses are required, and what is the corruption threshold?
- How old may a signed checkpoint be before reads fail closed?
- What happens to offline clients that return with a stale pinned checkpoint?
- Does the system need global ordering or only per-record monotonicity?
- What throughput and write latency are acceptable for each record mutation?
- Which metadata may the anchor operator learn (record update timing, frequency, tenant pseudonym, ciphertext digest)?
- How are tombstones retained after all ciphertext replicas and backups expire?
- How is witness state recovered without permitting checkpoint rollback?

## Prototype acceptance tests before selecting a provider

- Two concurrent writers from the same expected generation: exactly one CAS wins.
- Crash after object persistence but before anchor CAS: object remains an unanchored orphan.
- Crash after database CAS but before log append: retry/outbox reconciliation is deterministic and auditable.
- Crash after log append but before receipt delivery: idempotent retry returns the same logical transition.
- Restore object storage to an older snapshot: current anchor rejects the old digest.
- Restore the database to an older snapshot: witness checkpoint or external monotonic state detects the rollback.
- Present split views to different witnesses: quorum refuses to co-sign inconsistent histories.
- Replay an old signed receipt and old checkpoint: freshness policy rejects it.
- Remove or replace a witness: threshold policy and outage behavior are explicit.
- Tombstone followed by backup restore: the record cannot be resurrected.
- Verify that logs, metrics, traces, and receipts do not disclose plaintext openings, DEKs, owner IDs, or raw record identifiers.
- Measure write latency, checkpoint delay, witness quorum availability, storage growth, and recovery time under injected failures.

## Decision

Do not select a production anchor provider yet. Keep GenerationAnchor as the protocol boundary. The local FileOpeningStore is useful for encrypted-object persistence and deterministic testing, but it is not the freshness authority. The next implementation should be a fake remote transactional anchor and a deterministic append-only checkpoint/witness model, with failure-injection tests, before any cloud or hardware provider is chosen.

## References

- RFC 9162, Certificate Transparency Version 2.0: https://www.rfc-editor.org/rfc/rfc9162.html
- TCG TPM 2.0 Library Specification, Part 1, NV counter indexes: https://trustedcomputinggroup.org/wp-content/uploads/TPM-2.0-1.83-Part-1-Architecture.pdf
- PostgreSQL transaction isolation: https://www.postgresql.org/docs/current/transaction-iso.html
- PostgreSQL WAL durability and synchronous commit: https://www.postgresql.org/docs/current/runtime-config-wal.html

## In-memory witness protocol model added

The Go opening package now contains a small deterministic checkpoint/witness state machine:

- Log checkpoints use a versioned, domain-separated canonical message and Ed25519 signature. Log IDs and witness IDs are domain-separated hashes of their respective public keys, preventing an arbitrary identifier from being rebound to a different key. The checkpoint digest binds the signed fields and signature.
- A witness bootstraps from an out-of-band trusted checkpoint, pins its log identity, and accepts only a later checkpoint that references the exact prior checkpoint digest.
- The witness requires strictly increasing tree size and timestamp, verifies an injected consistency-proof verifier before state advancement, and returns an Ed25519 attestation over the checkpoint digest.
- Identical checkpoint replay is idempotent; rollback, same-size fork, wrong predecessor, wrong log, stale timestamp, invalid signature, and failed consistency proof are rejected without advancing state.
- A quorum verifier rejects duplicate witness identities and verifies signatures against an independently supplied key registry. The quorum helper enforces n > 3f and computes the minimum quorum with intersection greater than f.

This is only a protocol model. The current state-store implementation is an in-memory fake; no durable independently rollback-resistant witness store exists. The witness now accepts a concrete RFC 9162 consistency verifier backed by the pinned transparency-dev/merkle commit 29b90f24a06d3f3fc564771b568414cb76227931 (Apache-2.0). The adapter handles the empty-tree base case explicitly, verifies non-empty consistency proofs using the CT v2-compatible RFC 6962 Merkle hash construction, tests generated proof sequences and tampering, and has a dedicated fuzz target. The upstream test tree generates fixtures, while a separate test-only verifier implementing RFC 9162 Section 2.1.4.2 independently checks every old/new tree-size pair for a 31-leaf fixture against the adapter. A separate recursive test-only Merkle-root implementation checks every prefix root against the RFC 9162 definition. The proof generator is still shared with the dependency, so external published vectors or a second implementation remain useful additional evidence. No witness registry or key lifecycle, distributed log service, independent witnesses, or durable rollback-resistant checkpoint storage exists. The model must not be represented as anti-rollback protection until those components are independently implemented and reviewed.

## Consistency verifier dependency review

The selected proof-verification component is github.com/transparency-dev/merkle, pinned to commit 29b90f24a06d3f3fc564771b568414cb76227931 through its Go pseudo-version. The upstream repository is Apache-2.0 licensed, declares Go 1.22.7, and contains the RFC 6962 hash implementation, proof verification routines, and a reference in-memory tree for tests. Its main branch was updated on 2026-12-02. The adapter uses the RFC 6962 SHA-256 Merkle tree hash because RFC 9162 CT v2 retains the same domain-separated leaf/interior-node hashing profile. The verifier special-cases the empty-tree prefix because the upstream consistency verifier requires a non-empty prior tree.

The dependency is limited to proof construction/verification primitives; it is not a log service, signer, witness, state store, or trust anchor. Remaining validation includes independent cross-implementation proof vectors and review of the pinned upstream revision's API/behavior. Do not infer production suitability from the dependency selection alone.
