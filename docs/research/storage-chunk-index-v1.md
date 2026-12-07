# Chunk Index Experiment V1

**Status:** In-memory page-accounting model for random chunk lookup; not a durable index format.

## Layout under test

The prototype models a content-addressed chunk-location index with:
- 4,096-byte leaf pages;
- 48-byte fixed-width records: 32-byte chunk ID, 8-byte stored offset, 4-byte stored length, 4-byte plain length;
- 85 records per leaf page (the unused tail is page padding);
- 40-byte root fence entries containing the first chunk ID and leaf page number;
- one 4,096-byte root/fence page, supporting up to 102 leaf pages in this V1 model.

Entries are sorted by chunk ID. Stored offsets are assigned deterministically in that order. Raw indexes use plain chunk lengths; compressed indexes use the actual per-chunk DEFLATE payload lengths. Duplicate chunk IDs are collapsed before indexing and all input chunks are hash-verified.

This is a small sorted-page model, not a B-tree, on-disk format, crash-safe database, or protocol commitment. It deliberately returns ErrChunkIndexTooLarge instead of silently pretending to support a multi-level root.

## Lookup accounting

ChunkIndex.LookupMany performs a batch of point lookups:
- charges one root/fence page per batch;
- charges each distinct leaf page touched once;
- reports index bytes read as pages touched × 4,096;
- reports binary-search record comparisons and unique IDs returned.

The benchmark selects the chunk IDs intersecting the same 256-byte midpoint range used by the random-range experiment. It builds the index over the deduplicated before/after chunk population, then compares raw and DEFLATE stored-length indexes for fixed, CDC, and schema-aware chunking.

This models a cold batch where root and leaf pages are read once for the batch. It does not model page cache, OS readahead, B-tree levels, bloom filters, LSM compaction, index updates, manifest lookup, device latency, or concurrent access.

## Tests and reproduction

Tests verify sorted IDs, contiguous offsets, raw/compressed stored lengths, deduplicated batch lookups, page accounting, and explicit rejection when the root fence directory exceeds one page.

From sdk/go:

~~~sh
go test ./storagebench
go test -run '^$' -bench '^BenchmarkChunkIndexRangeLookup$' -benchtime=1x -benchmem -count=1 ./storagebench
~~~

## Interpretation rules

- Index bytes are additional to chunk payload bytes; do not omit the index bill when comparing storage or retrieval costs.
- Root and leaf pages are logical 4 KiB page reads in the model, not measured device I/O.
- A batch amortizes the root page across all chunk lookups; separate cold single-key requests would have a different bill.
- The index is keyed by chunk ID only. Object manifests, version roots, and lifecycle metadata need their own lookup structures.
- The single-root limit is an explicit prototype bound, not a claim that the index scales to production corpus size.

## Next gates

1. Replace the one-page root assumption with a multi-level tree or a measured B-tree/LSM implementation.
2. Add durable page serialization, checksums, atomic updates, and crash recovery.
3. Measure random cold-cache device reads and p50/p95/p99 latency.
4. Account for manifest and object-ID lookup, index update/write amplification, compaction, and recovery.
5. Re-run against a captured public-chain corpus before selecting an index structure.
