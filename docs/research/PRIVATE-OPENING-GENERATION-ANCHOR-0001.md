# Private opening generation anchor protocol 0001

**Status:** interface and in-memory adversarial tests only; no trusted production anchor selected or implemented.

## Security objective

The stored-record codec's local StorageGeneration field is attacker-controlled when read from a backup or disk. This protocol introduces an independently protected statement binding a stable RecordID to the current generation and SHA-256 digest of the complete canonical StoredOpening bytes. A tombstone is a monotonic terminal state for that RecordID.

The anchor is a freshness oracle, not a substitute for AEAD authentication. The expected Context still comes from an independent authorization/database boundary, and the wrapped DEK provider must authenticate its context and key metadata.

## Interface contract

The Go GenerationAnchor interface exposes:

- Load(recordID): return the current durable AnchorRecord or ErrAnchorNotFound.
- CompareAndSwap(recordID, expected, next): atomically replace exactly the expected prior state; nil expected means create-if-absent.

A production implementation must provide linearizable per-record CAS, durable commit semantics, authenticated caller authorization, independent rollback resistance, auditability, and explicit outage behavior. A process-local map, local file, or database restored from the same backup domain as the ciphertext is not an independent anchor.

## Commit protocol

1. Read the current anchor state. For first creation, require ErrAnchorNotFound.
2. Construct the next immutable StoredOpening with generation 1 for create, or exactly previous generation + 1 for update.
3. Marshal the complete canonical bytes and durably persist the immutable generation object.
4. CAS the anchor from the observed prior state to (RecordID, generation, SHA-256(encoded), active).
5. Only after successful anchor CAS is the object committed/current. If CAS fails, retain or garbage-collect the unanchored object under an explicit orphan policy; never treat it as current.
6. On load, fetch the anchor first, reject tombstones, compare the digest of the complete bytes, then call VerifyAnchoredOpening / DecodeStoredOpeningFor with independently expected Context, unwrap the DEK, and AEAD-open.

The object must be persisted before the anchor advances. This ordering can leave an unanchored orphan after a crash, but cannot make a not-yet-durable object authoritative. Storage should use immutable generation-specific objects or an equivalent transactional staging mechanism; overwriting the only prior object before CAS would make failed updates unrecoverable.

## Tombstones

Deletion advances the anchor generation and sets Deleted=true with an all-zero digest. The tombstone is terminal for the RecordID: the same ID cannot be recreated. Local ciphertext and backups are cleaned up only after the tombstone is durably committed. Tombstones must be retained for at least the maximum lifetime of any backup or replica that could resurrect the record; a permanent registry or explicit expiry/reuse protocol is required before ID reuse can be considered.

## Failure semantics

- Anchor unavailable: fail closed for reads and writes that require freshness; do not fall back to local generation.
- CAS conflict: another writer won; reload and reconcile, never blindly overwrite.
- Object persisted but CAS failed: orphan, not committed.
- Anchor advanced but object missing/corrupt: fail closed and recover only from bytes matching the anchored digest.
- Restored stale backup: digest/generation mismatch; reject.
- Anchor backup rollback: catastrophic trust-boundary failure unless the anchor provider itself has independent monotonic recovery.

## What is and is not implemented

Implemented in the prototype:
- A GenerationAnchor interface with explicit Load and CAS semantics.
- A helper that advances exactly one generation and binds the full encoded object digest.
- A load verifier that checks the external anchor before decoding and checking expected context.
- An in-memory fake used only for tests, including stale-writer, generation-skip, object-mutation, snapshot-rollback, and tombstone-resurrection cases.

Not implemented:
- A production anchor service, authentication/authorization, consensus or linearizability proof, durable monotonic storage, service backup/recovery, rate limits, audit pipeline, immutable object store, multi-process file adapter, or operational tombstone retention.
- The in-memory test implementation is not secure storage and does not provide rollback resistance across process restarts.

## Repository coordinator prototype

The Go `OpeningRepository` now composes an `ImmutableOpeningStore` with the `GenerationAnchor` contract:

- `Commit` serializes a StoredOpening, computes SHA-256 over the complete canonical bytes, persists by content digest with PutIfAbsent, and only then advances the anchor by CAS.
- `LoadCurrent` reads the anchor first, fetches exactly the digest it names, and verifies digest, generation, and independently expected Context before returning.
- `Delete` advances a terminal tombstone and intentionally leaves object/backup cleanup to a separate retention operation.
- The in-memory object store tests idempotent retries, orphan behavior after anchor CAS failure, generation replacement, and tombstone behavior.

The content-addressed key avoids a failed generation-CAS attempt permanently occupying a mutable generation slot: retrying identical bytes is idempotent, while different bytes have a different digest. A real implementation must make PutIfAbsent durable before success and must not overwrite existing digest keys.

This is coordinator logic and in-memory test infrastructure only. There is still no durable object store, independent trusted anchor provider, transactional cross-service commit, backup/replica cleanup, or production recovery workflow.
