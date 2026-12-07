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

Writers now serialize through a persistent advisory flock file on Unix (Linux/macOS); the kernel releases the lock if the process exits or crashes. Platforms without the Unix lock implementation fail closed. The lock serializes writers and pruning, but it does not yet lease readers. `PruneChunkArchiveGenerations` is therefore explicitly **quiescent/offline only**: callers must stop all path-based readers before pruning. It retains the newest requested count plus the generation referenced by ARCHIVE_HEAD, and removes abandoned `.stage-*` directories and temporary `.ARCHIVE_HEAD-*` files left by interrupted publication. Online reader-safe garbage collection requires generation leases and is not implemented.

Process-termination tests use child processes that call `os.Exit` at the four archive publication boundaries: generation synced, generation published, temporary HEAD synced, and HEAD published. These tests establish process-crash visibility, not power-loss or kernel/filesystem fault behavior. Linux/macOS durability validation, filesystem fault injection, authenticated availability, and reader leases remain open. SHA-256 detects corruption but is not an adversarial authenticity proof when an attacker can rewrite both data and metadata.

## Reproduction

From sdk/go:

~~~sh
go test -run TestChunkArchive -count=1 ./storagebench
go test -race -run TestChunkArchive -count=1 ./storagebench
~~~

## Next gates

1. Add process-termination tests at each archive publication boundary.
2. Validate directory fsync and rename behavior on Linux and macOS.
3. Add single-writer process locking or a multi-writer publication protocol.
4. Add safe generation retention/garbage collection.
5. Benchmark cold-cache ReadAt, index-page reads, range amplification, archive creation cost, and write amplification.
6. Only then add explicit per-chunk codecs and authenticated availability proofs.
