# Immutable Raw Chunk Archive V1

**Status:** Experimental local persistence prototype. This format is not a network protocol, consensus commitment, or production storage guarantee.

## Scope

The index snapshot store persists metadata pages only. The chunk archive adds the missing payload plane:

- deduplicate supplied chunks by content ID;
- sort unique IDs in the same bytewise order used by BuildChunkIndex;
- stream raw payload bytes consecutively to a staged chunks.dat while computing its digest;
- build index offsets against those exact bytes;
- serialize the complete checksummed index tree;
- bind root, page IDs/page bytes, payload digest, and payload size into a domain-separated generation digest;
- publish a checksummed ARCHIVE_HEAD only after all generation files and the generation directory are synced.

Layout:

~~~text
ARCHIVE_HEAD
archive-generations/<generation-id>/
  root.bin
  page-XXXXXXXXXX.bin
  chunks.dat
~~~

The head contains a versioned generation ID, root hash, payload hash, and checksum. Generation directories are immutable and content-addressed. Identical inputs reuse the same generation.

## Read path

LoadChunkArchiveSnapshot verifies the head, root, all page checksums, generation digest, full index tree, contiguous payload offsets, and payload-file size. It returns the validated index and payload path.

ReadChunkArchiveChunks performs batched index lookup, opens the regular payload file, uses ReadAt only for selected records, and verifies each returned payload's content ID and declared raw length. It reports index page/byte accounting separately from payload bytes actually read. ReadFixedArchiveRange, ReadCDCArchiveRange, and ReadSchemaArchiveRange combine manifest intersection selection, index lookup, disk reads, content verification, and logical reconstruction into one call.

The tests exercise end-to-end fixed-range reconstruction by selecting only intersecting IDs, reading those chunks from disk, then passing the selected chunks to the existing logical range reconstruction validator.

## Evidence and limits

Tests cover:

- exact disk-backed reconstruction of cross-chunk fixed, CDC, and schema-aware ranges;
- confirmation that a fixed 777-byte request reads only its two intersecting 1 KiB chunks (2,048 payload bytes);
- index lookup and payload-byte accounting;
- deduplication and deterministic generation reuse;
- payload corruption detected both during snapshot load and individual chunk retrieval;
- HEAD checksum corruption rejected.

This first version stores raw chunks only. Compressed chunks require an explicit codec field and separate stored/plain length semantics; the current disk reader deliberately rejects compressed index entries rather than guessing a codec.

Writers and GC serialize through an exclusive persistent advisory flock on Unix (Linux/macOS); the kernel releases it if the process exits or crashes. Readers acquire the same publication lock in shared mode, resolve and validate ARCHIVE_HEAD, then acquire a shared per-generation lease before releasing the publication lock. The payload descriptor remains open for the handle lifetime, and reads use that descriptor rather than reopening a path. This prevents GC from racing the HEAD-to-lease handoff. Platforms without the Unix lock implementation fail closed.

`OpenChunkArchiveSnapshot` returns a leased handle; callers must call `Close`. Reader open validates HEAD, the complete index tree, generation commitment, and payload-file size without scanning the payload bytes. This avoids O(archive-size) startup cost for a small random read. Process death also releases the kernel lease. `ChunkArchiveSnapshot.ReadChunks` performs content-ID and length verification using positional reads through the pinned descriptor. `LoadChunkArchiveSnapshot` remains the full payload-integrity audit and streams the entire payload; the metadata-only `LoadChunkArchiveSnapshotMetadata` is the fast reader-open path. Consequently, corruption in an unselected chunk is discovered only when that chunk is read or a full audit is run. `PruneLeasedChunkArchiveGenerations` holds the exclusive publication lock and only deletes non-retained generations for which it can acquire the generation lease exclusively and non-blockingly. Busy generations are skipped, not waited on. The current HEAD plus the newest requested count are always retained.

The leased API now also exposes `ReadFixedArchiveSnapshotRange`, `ReadCDCArchiveSnapshotRange`, and `ReadSchemaArchiveSnapshotRange`. These accept an already-open `ChunkArchiveSnapshot`, perform manifest intersection selection and batched index lookup against that snapshot's immutable index, then use `ChunkArchiveSnapshot.ReadChunks` for content-verified positional reads through the pinned descriptor. This keeps the generation lease active for the payload I/O and removes the unsafe caller-managed path reopen from long-lived range readers. The original path-based `ReadFixedArchiveRange`, `ReadCDCArchiveRange`, and `ReadSchemaArchiveRange` remain available for controlled/offline experiments and do not acquire a lease. `TestLeasedArchiveLogicalRangeReadersPinGeneration` publishes a replacement HEAD, runs GC while the old snapshot remains open, reconstructs fixed/CDC/schema ranges from the old generation, closes the handle, and verifies that the old generation becomes collectible only afterward.

`PruneChunkArchiveGenerations` is now a compatibility entry point that delegates to the lease-aware collector. It acquires the exclusive publication lock and only removes generations whose exclusive lease can be acquired non-blockingly. `PruneLeasedChunkArchiveGenerations` is the explicit API for the same online-safe behavior. Readers using `OpenChunkArchiveSnapshot` are protected across HEAD switches and pruning. Legacy path-based readers still do not hold leases and remain caller-managed; they must be quiesced before any generation collection.

Process-termination tests use child processes that call `os.Exit` at the four archive publication boundaries: generation synced, generation published, temporary HEAD synced, and HEAD published. These tests establish process-crash visibility, not power-loss or kernel/filesystem fault behavior. Linux/macOS process-crash validation exists, but power-loss/filesystem fault injection and authenticated availability remain open. Reader leases are implemented for the new handle API; legacy path-based reads remain outside that protection. SHA-256 detects corruption but is not an adversarial authenticity proof when an attacker can rewrite both data and metadata.

## Reader-open cost benchmark

`BenchmarkArchiveReaderOpenVsFullAudit` compares the metadata-only leased reader-open path against the full payload-integrity audit over the same 8 MiB archive. It reports allocations and elapsed time; the audit reports payload throughput. This benchmark is intentionally a warm-cache baseline, not a cold-cache claim. Cold-cache random I/O, filesystem cache eviction, and device-level latency remain separate measurements.

## Reproduction

From sdk/go:

~~~sh
go test -run TestChunkArchive -count=1 ./storagebench
go test -race -run TestChunkArchive -count=1 ./storagebench
~~~

## Next gates

1. Add filesystem-fault and power-loss injection beyond the existing process-termination tests.
2. Migrate any future long-lived readers to `OpenChunkArchiveSnapshot`; never run the legacy offline prune concurrently with readers.
3. Benchmark cold-cache ReadAt, index-page reads, range amplification, archive creation cost, and write amplification.
4. Specify explicit per-chunk codecs before persisting compressed payloads.
5. Design authenticated availability proofs and threat-model keyless integrity separately from corruption detection.
