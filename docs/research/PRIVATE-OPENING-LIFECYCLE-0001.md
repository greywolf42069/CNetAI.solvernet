# Private Commitment Opening Lifecycle 0001

- Date: 2026-12-06
- Status: Security design proposal; not an accepted production implementation profile
- Scope: Randomness, custody, recovery, use, rotation, and destruction of Private Collateral V1 data/policy openings
- Depends on: `PRIVATE-COLLATERAL-COMMITMENT-PROFILE-V1-DESIGN-0001.md`, `PRIVATE-COLLATERAL-CLAIM-SCHEMA-V1-DESIGN-0001.md`, `THREAT-MODEL-v0.md`, and the selected proof-system profile (not yet selected)

## 1. Decision boundary

The V1 commitment profile requires two secret 32-byte factors:

- `dataBlindingFactor`, used with the canonical 224-byte collateral claim;
- `policyBlindingFactor`, used with the canonical 64-byte policy payload.

They MUST be generated as separate outputs from a cryptographically secure random-bit generator (RBG), and MUST NOT be derived from one another, from public values, from timestamps, block hashes, user identifiers, transaction hashes, or a deterministic application seed.

The opening material is not a key-encryption key, signing key, or AEAD key. It is secret protocol material whose secrecy provides the intended hiding against offline candidate testing. The canonical payloads are also confidential under this profile because the claim contains the balance and the policy may contain sensitive business rules.

This document defines required lifecycle properties and an implementation gate. It does not select a cloud KMS, HSM, database, AEAD suite, proof backend, or production RNG certification boundary. Those choices require deployment requirements and measured implementation evidence.

## 2. Security objectives and assets

| Asset | Required property | Consequence of compromise/loss |
|---|---|---|
| Data opening | Confidentiality, integrity, recoverability for the authorized lifetime | Disclosure enables candidate testing against the data commitment; loss prevents opening/proving the claim |
| Policy opening | Confidentiality, integrity, recoverability for the authorized lifetime | Disclosure enables policy testing/linking; loss prevents proving the committed policy opening |
| Wrapping key / KMS authority | Confidentiality, integrity, tightly scoped use | Compromise may expose all opening records within its authority |
| RBG state and entropy inputs | Unpredictability and protected lifecycle | Weak or cloned state can cause predictable or repeated factors |
| Opening metadata | Integrity and context binding | Substitution can associate a valid secret with the wrong claim, owner, app, or commitment |
| Backups and replicas | Same confidentiality and integrity as primary records | A forgotten replica can defeat deletion or preserve a compromised opening |

The design must preserve these distinct properties:

1. **Commitment hiding:** factors remain secret and unpredictable.
2. **Opening integrity:** the stored payload/factor pair is authenticated and bound to the intended commitment and context.
3. **Availability:** authorized owners can recover the opening for the required lifetime.
4. **Least privilege:** ordinary operators, logs, analytics, and unrelated services do not receive openings.
5. **Lifecycle correctness:** rotation, revocation, deletion, backup, and recovery do not silently alter protocol meaning.

Encryption at rest alone does not establish all five properties.

## 3. Randomness requirements

### 3.1 Required source properties

Production generation MUST use an operating-system or hardware-backed cryptographic RBG with a documented entropy and reseeding model. The implementation review MUST identify the actual platform source, runtime API, dependency version, initialization behavior, fork/VM snapshot behavior, failure behavior, and supported deployment platforms.

Use the NIST SP 800-90 series as the evaluation baseline:

- SP 800-90B addresses entropy-source design, validation, and health testing.
- SP 800-90A specifies DRBG mechanisms.
- SP 800-90C specifies constructions combining entropy sources and DRBG mechanisms.

SP 800-90C is final (September 2025). SP 800-90B has published errata identified by NIST; the implementation review must check the current errata rather than cite the 2018 publication in isolation.

The application MUST NOT implement its own entropy collector, DRBG, or pseudo-random generator. It MUST NOT fall back to timestamps, process IDs, counters, block data, a hash of public inputs, or a non-cryptographic random API when the secure source fails.

### 3.2 Factor generation

For each new commitment:

1. Request exactly 32 bytes from the approved RBG interface for the data factor.
2. Make a separate 32-byte request for the policy factor.
3. Reject and fail closed if either request errors, returns an incomplete result, or returns the all-zero value (the latter is a defensive profile rule, not an entropy test).
4. Do not retry indefinitely. A bounded retry may be used only for the all-zero defensive check; an RNG API error aborts the operation.
5. Do not return a commitment, publish a capability, or enqueue proof work until both factors and their protected opening record have been durably committed.
6. Never expose factor bytes through errors, metrics, tracing, logs, panic output, test diagnostics, or public APIs.

The factors must be independent draws from the approved RBG. They need not come from two separate physical entropy devices; the RBG construction and its security strength are the relevant boundary. The data and policy factors must never be copied, derived from one another, or reused across commitments.

A 256-bit output length is not by itself evidence of 256 bits of entropy. The RBG's seed strength and entropy-source assumptions govern the actual security claim.

### 3.3 Process and infrastructure cloning

The deployment review must explicitly test container/VM snapshot restoration, process fork, concurrent workers, host suspend/resume, cold start, and RBG initialization failure. A restored process must not continue from cloned application-managed generator state. Use platform APIs whose RBG implementation handles reseeding and process lifecycle correctly; do not cache a seed in application memory and instantiate ad hoc per-worker generators.

No commitment operation may proceed in a degraded mode when the RBG's health or availability is unknown.

## 4. Opening record format and context binding

The record format must be versioned and deterministic. It is an encrypted storage envelope, not a new public commitment preimage.

A logical record contains:

- record format version;
- stable record identifier (opaque, unique within the storage namespace);
- owner/tenant identity (opaque internal identifier);
- application domain and operation hash;
- claim schema hash and policy schema hash;
- data commitment and policy commitment;
- canonical claim payload bytes (exactly 224 bytes);
- canonical policy payload bytes (exactly 64 bytes);
- data and policy factors (32 bytes each);
- creation time and retention/deletion policy metadata;
- encryption suite identifier, key identifier, and key epoch;
- optional proof-job references that contain no opening material.

The encrypted record MUST authenticate its context as AEAD associated data (AAD), or an equivalent authenticated envelope binding. At minimum, AAD must bind the record version, stable record identifier, owner/tenant, application domain, operation hash, schema identities, both public commitments, and content-key epoch. The record identifier prevents ciphertext substitution between distinct records even when their other context fields happen to match. This prevents moving a valid ciphertext into another owner's or another commitment's record slot without detection.

The record MUST be rejected if the decrypted payload length, schema, commitment, owner, app, operation, or version does not match the authenticated envelope. Opening verification MUST recompute both commitments from the exact canonical payload bytes and factors before the material is used in proof generation.

Do not store plaintext factors in ordinary database columns, object metadata, cache keys, filenames, queue messages, or search indexes. Do not put factors in a public proof-job payload. A proof worker should receive an authenticated, narrowly scoped handle or a short-lived protected channel to the opening service; the precise design depends on the selected prover trust model.

## 5. Encryption and key custody

### 5.1 Candidate storage pattern

The default architecture to evaluate is envelope encryption:

- Generate a fresh data-encryption key (DEK) for an opening record or a narrowly scoped record group.
- Encrypt the complete logical opening record with a reviewed AEAD implementation.
- Wrap the DEK under a key-encryption key (KEK) managed by a KMS/HSM or an equivalently isolated key service.
- Store ciphertext, nonce/IV, authentication tag, wrapped DEK, non-secret key identifiers, and authenticated metadata.
- Keep KEKs out of the application database and source repository.

This is a candidate architecture, not a final provider selection. The AEAD algorithm, nonce policy, per-key usage limits, KMS trust boundary, availability model, and key separation must be specified before implementation.

The wrapping key and the opening factors have different purposes and MUST NOT be the same key. Do not reuse the blinding factors as encryption keys or derive an AEAD key directly from either factor.

### 5.2 Access control

- Separate permission to request a proof from permission to export or disclose an opening.
- Use workload identity and narrowly scoped service authorization; avoid shared static credentials.
- Bind access decisions to owner, application, operation, commitment IDs, purpose, and expiry.
- Require explicit authorization for export or human-readable disclosure.
- Keep operators from having routine plaintext access. If an operator can access the KMS and the application process, document that collusion boundary rather than describing the system as operator-private.
- Record access metadata (principal, purpose, record ID, decision, time, key ID) without recording plaintext, factors, ciphertext keys, or sensitive payload fields.
- Rate-limit and alert on bulk opening access, unusual owner/commitment fan-out, repeated failures, and export attempts.

A KMS/HSM protects key material and gates cryptographic operations; it does not automatically prevent a compromised authorized application from requesting decryption. The threat model must include that application compromise.

## 6. Memory, process, and telemetry boundaries

Opening material necessarily exists in plaintext in some process during commitment construction and proof generation unless a stronger confidential-computing boundary is selected.

Requirements:

- Minimize the number of processes and duration for which plaintext openings exist.
- Do not place openings in environment variables, command-line arguments, shell history, crash annotations, core dumps, heap profiles, debug endpoints, or ordinary tracing spans.
- Disable or tightly control core dumps and diagnostic capture for processes handling openings.
- Avoid unnecessary copies and use zeroization-capable buffers where supported.
- Treat zeroization as best-effort in managed runtimes: garbage collection, compiler copies, allocator behavior, swap, and crash capture can leave residual copies. Do not claim complete erasure based only on calling a wipe function.
- Do not include opening bytes in panic/error messages or test failure diffs.
- Do not persist prover witness files unless explicitly required; if persisted, treat them as opening records with the same encryption, access, retention, and deletion requirements.
- Ensure temporary files are created with restrictive permissions, encrypted storage, bounded lifetime, and cleanup on both success and failure.
- Make proof workers fail closed if the opening service or authorization service is unavailable.

If the chosen proof backend requires witness persistence or distributed proving, that introduces a new data-flow and trust boundary requiring its own review before integration.

## 7. Backup, recovery, and deletion

### 7.1 Recoverability

Opening records are not regenerable from public commitments. Backups are therefore part of the security design, not an optional operations detail.

- Back up encrypted records and the corresponding wrapped-key recovery material for the required retention period.
- Protect backup copies and archive keys separately from production online keys.
- Test restoration in an isolated environment and verify both commitment openings after restore.
- Document recovery quorum, operator roles, audit evidence, RTO/RPO, and the effect of losing a KMS account or key hierarchy.
- A backup restore must preserve record context and must not silently reactivate revoked capabilities or deleted authorization state.

NIST SP 800-57 Part 1 Rev. 5 is the baseline reference for key protection, backup/archive, compromise, and destruction policy. Retention must be based on the actual proof, dispute, and legal requirements; this document does not invent a retention duration.

### 7.2 Key rotation

Distinguish three different operations:

1. **KEK rotation:** rewrap the DEK under a new KEK. The opening plaintext, factors, commitments, and capability digest do not change.
2. **DEK rotation:** decrypt and re-encrypt the same opening record under a new DEK. The opening plaintext and commitments do not change.
3. **Blinding-factor rotation:** generate new factors and recompute data/policy commitments. This changes the public commitments and therefore changes the capability statement and any dependent proof references. It is a protocol migration, not routine key rotation.

Never describe KEK or DEK rotation as changing the commitment's blinding factor. Never silently replace a factor while retaining the old public commitment.

### 7.3 Deletion and crypto-erasure

Deletion must cover primary records, replicas, caches, temporary witness files, backups according to their retention policy, and key material that would permit decryption. Cryptographic erasure is only credible if all usable copies of the relevant wrapping/decryption keys are destroyed and no plaintext or alternate key copy remains.

A deletion workflow must report its scope and completion evidence; a tombstone alone does not erase ciphertext or backups. Legal retention and dispute obligations may constrain deletion and must be explicit before product promises are made.

## 8. Failure handling

| Failure | Required behavior |
|---|---|
| RBG unavailable or unhealthy | Abort before creating/publishing the commitment |
| Partial factor generation | Discard any generated factor; do not persist a partial opening |
| Encryption/authentication failure | Abort; do not return a commitment without a durable opening record |
| KMS unavailable | Fail closed for operations requiring opening; do not downgrade to plaintext storage |
| AAD/context mismatch | Reject and raise a security event without exposing decrypted material |
| Commitment opening mismatch | Reject; quarantine the record and preserve non-secret evidence |
| Backup restore mismatch | Do not serve the record; investigate key/version/context provenance |
| Suspected factor disclosure | Treat the affected commitment as privacy-compromised; assess re-commitment and capability migration |
| Suspected KEK compromise | Follow key-compromise response, rotate/revoke key authority, assess all wrapped records and access logs |
| Requested deletion incomplete | Report incomplete status; do not claim successful erasure |

Retries must be idempotent at the record-operation layer without reusing a factor accidentally. If an operation's result is uncertain after a crash, recover by checking a durable operation record; do not blindly regenerate and publish a second commitment under an ambiguous identifier.

## 9. Required adversarial and operational tests

Before production selection, implement tests for:

1. RNG error, short read, initialization failure, and all-zero defensive rejection.
2. Concurrent generation across workers; no factor reuse in the observed corpus.
3. Process fork, container clone, VM snapshot/restore, and cold-start behavior for the selected runtime/platform.
4. Data/policy factor separation and rejection of cross-factor substitution.
5. Commitment opening against exact canonical bytes; mutate each payload field and each factor.
6. Ciphertext bit flips, nonce/IV mutation, tag failure, wrapped-DEK substitution, and wrong-key rejection.
7. AAD mutation for owner, tenant, app, operation, schema, commitment, record version, and key epoch.
8. Cross-record ciphertext swaps and cross-tenant record swaps.
9. Unauthorized service, operator, proof worker, and export attempts.
10. Log, trace, panic, crash-dump, heap-profile, metrics, and temporary-file inspection for secret leakage.
11. KEK rotation and DEK rotation preserving exact opening and commitment values.
12. Blinding-factor rotation producing new commitments and invalidating old capability/proof references as specified.
13. Backup restoration with independent opening verification.
14. Deletion across primary, replica, cache, temporary storage, and backup expiry; verify no false success signal.
15. KMS outage, authorization outage, partial writes, process crash, and retry/idempotency races.
16. Proof worker compromise simulation to establish exactly which openings it can access and for how long.

Statistical randomness tests are not a substitute for validating the RBG construction or its entropy source. Passing a frequency test does not prove unpredictability.

## 10. Implementation gate

Do not implement a production opening service until the following are selected and recorded:

- target runtime and operating-system RBG APIs for every supported deployment platform;
- entropy/RBG assurance target and applicable certification requirements;
- AEAD suite, nonce strategy, and key usage limits;
- KMS/HSM or equivalent key custody and failure model;
- DEK granularity and KEK hierarchy;
- owner/tenant identity and access-control model;
- backup, retention, recovery, deletion, and incident-response policy;
- proof worker trust boundary and witness transport;
- secret-memory, crash-dump, swap, and telemetry controls.

The first implementation should be a local test harness that exercises the exact lifecycle and failure matrix using test-only keys and factors. It must not be presented as production custody or privacy-preserving collateral verification.

## 11. Current non-claims

This proposal does not establish:

- that the current implementation has a production CSPRNG integration;
- that any KMS/HSM provider is selected or configured;
- that opening records are encrypted or durably stored;
- that process memory can be completely erased;
- that an operator cannot collude with a prover or key service;
- that backups, deletion, or incident response are implemented;
- that a ZK proof keeps openings private from all proving infrastructure;
- that the commitment profile itself is accepted.

## 12. References

- NIST SP 800-90A Rev. 1, Recommendation for Random Number Generation Using Deterministic Random Bit Generators: https://csrc.nist.gov/pubs/sp/800/90/a/r1/final
- NIST SP 800-90B, Recommendation for the Entropy Sources Used for Random Bit Generation (check current errata): https://csrc.nist.gov/pubs/sp/800/90/b/final
- NIST SP 800-90C, Recommendation for Random Bit Generator (RBG) Constructions (final, September 2025): https://csrc.nist.gov/pubs/sp/800/90/c/final
- NIST SP 800-57 Part 1 Rev. 5, Recommendation for Key Management: https://csrc.nist.gov/pubs/sp/800/57/pt1/r5/final
