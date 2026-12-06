# Private opening storage and recovery design 0001

**Status:** design gate; no production persistence profile accepted.

## Scope and trust boundary

The stored object is the versioned binary StoredOpening codec. It contains the authenticated public context, AEAD nonce/ciphertext, and opaque provider-wrapped DEK metadata. It must never contain plaintext claim/policy openings or plaintext DEKs.

The codec is framing, not a security boundary. Every load must be addressed by an independently obtained expected Context; use DecodeStoredOpeningFor, not a record's self-declared identity. Then authenticate the opening ciphertext with the content AEAD and unwrap the DEK through a provider that authenticates the same context plus key ID/epoch. A decoded record is untrusted until both operations succeed.

## Required storage API semantics

A candidate adapter should expose these logical operations:

- **Create:** create only if the record ID is absent; never silently overwrite.
- **Load:** require expected record identity/context; return only a fully framed record.
- **Replace:** compare an expected generation/version and atomically replace; stale writers must fail rather than lose updates.
- **Delete:** create a durable deletion marker or tombstone before removing active ciphertext, with an explicit backup-retention policy.

The API must distinguish definite failure from an indeterminate commit result. If a rename succeeds but the containing-directory sync fails, the new value may be visible despite the error; callers must reload and reconcile rather than blindly retry.

## Crash-consistent file adapter candidate

If a local file adapter is prototyped, it must:

1. Use a private, pre-provisioned storage root with restrictive permissions; reject unexpected symlink/non-directory roots.
2. Derive filenames from a cryptographic hash of the record ID, never concatenate caller-controlled IDs into paths.
3. Write only the already encrypted StoredOpening encoding to a fresh temporary file in the same filesystem and directory.
4. Set restrictive file permissions, write all bytes, sync the file, close it, atomically rename over the target, then sync the containing directory.
5. Clean up abandoned temporary files on definite pre-rename failure without deleting the previous committed record.
6. Bound file size before allocation and use DecodeStoredOpeningFor on every read.
7. Serialize concurrent updates and enforce compare-and-swap generation semantics. A single-process mutex is not a multi-process lock.

Atomic rename alone is not enough: without a directory sync, power loss can lose the rename. A failed directory sync after rename is an indeterminate commit, not a safe rollback.

## Rollback and freshness

A local file plus an in-file generation counter does **not** prevent rollback. An attacker who restores an older complete directory restores the old counter too. Detecting rollback requires an independently protected monotonic anchor (for example, a remote append-only service, hardware monotonic facility, or trusted database transaction boundary). The anchor must bind record ID, generation, and digest of the complete stored object. If the anchor is unavailable, the system must fail closed for operations requiring freshness; it must not silently accept an older snapshot.

The prototype must not claim anti-rollback until a concrete anchor and its failure/recovery semantics are implemented and adversarially tested.

## Backup and recovery

Backups contain encrypted openings and wrapped DEKs only. Recovery must verify the external generation/digest anchor before use, validate expected context, unwrap through an authorized key provider, and authenticate the opening ciphertext. KEK rewrap can restore access without changing opening ciphertext. If the KEK is unavailable, recovery depends on a separately reviewed key-recovery process; copying a wrapped blob is not recovery.

Restoring an older backup must not reset the external monotonic anchor. Recovery should either replay to the anchored generation or stop for explicit reconciliation.

## Deletion and retention

Deleting a local file is not proof of cryptographic erasure: filesystem snapshots, SSD wear levelling, backups, replicas, crash dumps, and provider-side key backups may retain copies. A deletion tombstone must be committed to the trusted anchor before local cleanup. Backup expiration and key destruction must be separate, auditable operations. No deletion guarantee should be advertised until all replicas and backup retention paths are covered.

## Adversarial test matrix before accepting an adapter

- Fresh adapter instance loads the exact committed record after simulated process restart.
- Concurrent create/replace requests cannot overwrite one another or bypass generation checks.
- Injected write, file-sync, close, rename, and directory-sync failures preserve the previous committed object or report an indeterminate commit precisely.
- Truncated, oversized, malformed, cross-record, cross-tenant, stale-generation, and corrupted records fail closed.
- Symlink/path traversal attempts cannot escape the storage root.
- Rollback to an older valid encrypted snapshot is rejected by an independent monotonic anchor.
- Tombstone survives restart and prevents accidental resurrection from stale local copies.
- Backup restore is rejected when its generation/digest is older than the external anchor.
- Tests prove no plaintext opening or DEK is written to disk, logs, temp files, or error strings.

## Explicit non-claims

This document is a design proposal. There is no production file adapter, database, multi-process locking protocol, monotonic anchor, backup service, deletion guarantee, KMS/HSM provider, or operational recovery workflow. The current codec and its tests do not provide atomicity, freshness, or rollback protection.

## Current local content-addressed adapter prototype

A first local `FileOpeningStore` now implements the immutable content-addressed object interface. It requires an existing absolute private root with no group/other permission bits, opens it through Go's traversal-resistant `os.Root`, and verifies that the opened directory is the same filesystem object inspected before opening. The Go module baseline is 1.25.0; this prototype uses `os.Root.Link` for atomic create-if-absent publication.

For each object it verifies the supplied SHA-256 digest and size bound, writes encrypted bytes to a fresh mode-0600 temporary file, syncs and closes the file, hard-links the temporary inode to the digest name without replacing an existing object, removes the temporary name, and syncs the directory. If directory sync fails after publication, it returns an explicit indeterminate-commit error; callers must retry/reconcile by digest and must not advance the external anchor based on that error. Existing digest objects are accepted only after byte-for-byte equality verification. Reads require regular files, enforce the codec size bound, and re-check the digest.

The implementation serializes operations within one store instance. Cross-process create-if-absent is provided by filesystem link semantics, not by a process mutex. This is still a local adapter prototype: filesystem and platform durability semantics vary; the configured root and its parent path must remain operator-controlled; bind mounts and privileged filesystem manipulation are outside the `os.Root` boundary; no cross-platform durability claim is made; and no production anchor, multi-service transaction, backup, recovery, tombstone-retention, or cryptographic-erasure workflow exists. An injectable directory-sync failure test verifies that post-publication sync errors are classified as indeterminate and that an identical retry reconciles successfully. Reopen, concurrent idempotent put, corrupt-content rejection, symlink-root/escape rejection, root-permission rejection, regular-file mode, and repository restart tests are present. A quiescent maintenance method removes crash-left temporary names, but callers must externally stop all writer processes first; the store's mutex is process-local. Fault injection for write, file-sync, close, link, and cleanup failures remains an acceptance requirement.
