# Storage Economics, Compression, and Authenticated Pruning

- Status: Research programme; no algorithm selected
- Date: 2026-12-06
- Related: ADR-0007, ADR-0008, `native-block-store-format-v1.md`
- Terminology: "Blu-ray track" is an internal metaphor for a purpose-built, verifiable archival/storage system, not a claim of optical media or a finished design.

## Thesis

A chain should not pay the same permanent storage cost for every byte merely because that byte once appeared in a block.

SolverNet should separate:
1. **Consensus history:** what was accepted, in what order, under which rules.
2. **Current execution state:** the state needed to execute the next transition.
3. **Historical reconstruction data:** transactions, witnesses, diffs, payloads, and artifacts needed to replay or audit.
4. **Verification evidence:** commitments, proofs, certificates, and the data needed to verify them.
5. **Private application data:** encrypted payloads governed by namespace and retention policy.

These classes have different retention requirements. Pruning one class must never silently weaken a guarantee made about another.

The research goal is to minimize bytes and I/O per useful, independently verifiable fact—not simply maximize a compression ratio.

## Storage lifecycle tiers

A logical object may move between physical tiers without changing its object ID or canonical meaning:

- **Hot:** active execution state, recent blocks, pending writes, frequently accessed indexes.
- **Warm:** recent checkpoints, state deltas, replay windows, current epoch manifests.
- **Cold:** compressed immutable history, old snapshots, archived payloads and evidence.
- **External/leased:** data retained by an explicitly identified provider or operator under a verifiable availability/retention contract.

Tier movement is a storage operation, not a consensus transition. A tier migration must preserve object bytes or provide a verifiable canonical decoding to the same bytes. A local `HasObject` response is not proof that any other party can retrieve the object.

Retention classes are attached to typed objects and manifests, not inferred from age alone. Canonical commitments and minimal verification material may outlive the payloads they commit to.

## Compression research directions

No single codec is expected to win across all object classes. Every candidate must be evaluated on real representative chain traces and adversarial inputs.

### A. Structural compression

- Delta encode monotonically increasing heights, timestamps, sequence numbers, and repeated parent references where the schema permits it.
- Dictionary encode repeated addresses, selectors, type tags, profile IDs, and common schema strings.
- Deduplicate identical immutable subobjects by content ID.
- Store state snapshots as authenticated structural sharing rather than repeatedly serializing unchanged subtrees.
- Encode ordered transaction/receipt fields in typed batches when this preserves exact canonical reconstruction.

Structural compression should precede entropy coding: avoid spending CPU compressing redundancy that the schema can remove deterministically.

### B. Entropy compression

Evaluate established codecs (for example, zstd and a carefully selected LZ-family baseline) before inventing a new entropy coder. Measure:
- compression ratio by object class;
- encode/decode throughput and tail latency;
- peak memory and allocation count;
- random-access penalty and chunk amplification;
- decompression behavior on malformed/adversarial inputs;
- cross-version reproducibility and implementation availability.

A custom codec is justified only if trace-based measurements show a material advantage after accounting for complexity, auditability, portability, and worst-case behavior.

### C. Workload-aware representations

Potentially valuable formats include:
- columnar batches for repeated fixed-schema metadata;
- sorted key/value runs for historical indexes;
- content-addressed chunk manifests for large payloads;
- sparse/delta state snapshots;
- dictionary-scoped compression for repeated private application schemas.

Compression dictionaries are protocol/data artifacts: their IDs, versions, and hashes must be committed. A decoder must never silently substitute a different dictionary.

### D. Privacy-aware compression

Compress plaintext before encryption where the threat model permits it. Compression after encryption is generally ineffective. However, compressing attacker-controlled and secret data together can create length side channels. Private namespaces must not share compression contexts across security principals by default. Expose compressed length only where policy permits it, and consider padding for high-risk use cases.

## Authenticated pruning

Pruning is safe only when the system states exactly what remains verifiable after deletion.

A pruned history can retain:
- a canonical checkpoint and parent-linked history accumulator;
- authenticated state root and schema/profile identity;
- finality/acceptance evidence;
- transaction/data commitments;
- compact inclusion/consistency proofs;
- evidence manifests and verifier versions;
- explicit declarations of which payloads/witnesses are no longer locally available.

Candidate authenticated structures:
- Merkle Mountain Range (MMR) or another append-only accumulator for sequence inclusion and consistency;
- sparse Merkle or Verkle-style authenticated state structures for state membership/non-membership;
- content-addressed DAG manifests for object reachability and chunk integrity;
- checkpoint certificates binding accumulator root, state root, epoch, and retention policy.

These are candidates, not a selected cryptographic design. Each introduces proof-size, update-cost, implementation, and cryptographic-agility tradeoffs. Avoid committing to a structure before benchmarking and independent review.

### Pruning classes

| Class | May prune? | Minimum retained evidence |
|---|---|---|
| Rebuildable local indexes | Yes, rebuild at any time | Source object references |
| Superseded state snapshots | Yes, under checkpoint policy | New snapshot, lineage/transition evidence |
| Old state deltas | Conditional | Replay window or independently verifiable checkpoint |
| Transaction payloads | Conditional | Commitment, inclusion evidence, declared availability status |
| Private plaintext | Per policy | Ciphertext/commitments as required; key lifecycle record |
| Encrypted payloads | Per policy/contract | Explicit retention outcome and any required audit/dispute evidence |
| Canonical record commitments | No silent deletion | Durable authenticated history/checkpoint |
| Finality and migration evidence | Not while relied upon | Verifier-compatible evidence or explicit loss-of-verifiability status |

"Pruned" must not be conflated with "available elsewhere", "recoverable", "deleted everywhere", or "still replayable".

## The three proofs a storage system must not conflate

1. **Integrity:** retrieved bytes match a committed identifier.
2. **Availability:** a defined set of parties can retrieve the bytes under a defined challenge/retention window.
3. **Validity:** the bytes and transition satisfy the claimed execution or protocol rules.

A hash gives an integrity check. It does not provide availability or validity. A proof of execution does not necessarily make its input data available. A storage receipt is meaningful only under a specified challenge model, collateral/failure model, and time window.

## Cost model and benchmark protocol

For every dataset, record:
- raw bytes by object class;
- encoded bytes and compression ratio;
- write amplification and read amplification;
- CPU time for encode/decode;
- p50/p95/p99 random and sequential read latency;
- peak RSS and allocations;
- proof generation and verification cost;
- pruning/GC scan time and bytes reclaimed;
- recovery time after injected interruption;
- cost to reconstruct a requested historical range.

Compare against at least:
1. raw canonical encoding;
2. a standard general-purpose compression baseline;
3. structural/delta encoding without entropy compression;
4. combined structural plus standard compression.

Use identical fixtures and hardware, publish dataset hashes and benchmark commands, and report per-class results. Do not report only an aggregate ratio: a win on repetitive headers must not hide a regression on transaction payloads or proofs.

The initial fixture corpus should include synthetic worst cases and captured, legally publishable representative traces. Sensitive private operational data must not be copied into the public repository.

## Failure and adversarial requirements

- Bit flips, truncation, reordering, duplicate chunks, missing chunks, and wrong dictionaries.
- Decompression bombs, extreme expansion ratios, huge declared sizes, integer overflow, and CPU-exhaustion inputs.
- Recompression that changes canonical bytes or object IDs.
- Pruning an object still referenced by a live instance, dispute, or retention lease.
- A checkpoint whose accumulator is valid but whose required data is unavailable.
- A malicious provider that acknowledges storage but withholds data at challenge time.
- Cross-chain, cross-epoch, cross-namespace object substitution.
- A codec upgrade that cannot decode historical objects or yields divergent output across implementations.
- Key destruction while a policy still requires private payload disclosure or audit.
- GC crash midway through mark/sweep and concurrent object publication.

Every decoder must be fuzzed. Every storage commit and prune operation must be tested under fault injection. Any failure to establish required references or durability aborts the operation.

## Initial research sequence

1. Freeze object classes, retention semantics, and the guarantees each class must preserve.
2. Build a deterministic synthetic corpus with known byte counts and hashes.
3. Benchmark raw encoding and standard codecs per object class.
4. Prototype structural deduplication and delta snapshots independently of the backend.
5. Define authenticated checkpoint/accumulator candidates and generate proof-size/cost comparisons.
6. Build crash-injectable local object storage and authenticated mark/sweep.
7. Test archive retrieval and verification after deleting local execution state.
8. Only then evaluate novel codec or pruning schemes.

## Success criteria

A proposal advances only if it demonstrates:
- byte-exact reconstruction where reconstruction is promised;
- unchanged object IDs and authenticated commitments;
- explicit and correct proof of what remains verifiable after pruning;
- lower total storage or I/O cost on representative traces, including index/proof overhead;
- bounded worst-case CPU and memory;
- cross-implementation deterministic decoding;
- recoverability after crashes and partial writes;
- no weakening of availability, validity, or privacy claims hidden behind a compression ratio.

## Open research questions

- Which data dominates real storage growth: state trie churn, receipts/logs, calldata, witnesses, indexes, or duplicated snapshots?
- What is the optimal chunk size for compression, random access, proof construction, and repair?
- Can content-addressed state subtree reuse materially reduce write amplification under realistic churn?
- Which authenticated accumulator gives the best balance of proof size, append cost, and pruning support?
- How should the protocol price or schedule archival availability without turning local pruning into a centralization pressure?
- Can expiring mini-chains release payload storage while preserving independently verifiable finalization evidence?
- What metadata remains exposed through object sizes, access patterns, retention receipts, and disclosure proofs?
