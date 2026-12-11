# Chunk Index Experiment V2 — Multi-Level Pages

**Status:** In-memory multi-level page model. Not a durable database or protocol format.

## Why V2 exists

The V1 single-root prototype could address only 102 leaf pages × 85 chunk records = 8,670 unique chunks. At 4 KiB chunks, that is roughly 33.9 MiB of unique payload: not a useful chain-scale ceiling. V2 removes that artificial limit by adding internal pages.

## Layout

- 4 KiB leaf pages with 48-byte chunk records (84 entries per page).
- 4 KiB internal pages with 40-byte child fences (101 children per page).
- A 4 KiB root/fence page with up to 101 child pages.
- Additional internal levels are built until the root can address the top level.
- Page IDs are assigned deterministically from one; chunk records remain globally sorted by content ID.

A lookup descends the root and internal fences using the first content ID in each child page, then binary-searches the selected leaf. Batched lookups charge the root once and each distinct internal or leaf page touched once. Duplicate requested IDs are coalesced before traversal.

## Fixed page encoding

Each page is exactly 4,096 bytes:
- 16-byte header: magic, version, level, reserved bytes, page ID, and record count;
- 4,048-byte payload area;
- 32-byte domain-separated SHA-256 checksum over the header and payload area.

This leaves 84 leaf records (84 × 48 = 4,032 bytes) or 101 internal fences (101 × 40 = 4,040 bytes), with canonical zero padding. Root page ID is zero; child page IDs are non-zero. Decoding rejects invalid framing, checksum mismatch, non-zero reserved/padding bytes, unsorted records, invalid lengths, and self-referential page fences.

The checksum detects accidental corruption; it is not an authenticated root or proof against an attacker who can rewrite both page and checksum. A future authenticated index must bind page hashes into a commitment.

The complete-tree API is also implemented: EncodeChunkIndex serializes the root and every child page; DecodeChunkIndex reconstructs the tree and entry list. ValidateChunkIndex checks root/child levels, sorted fences, first-key consistency, unique page ownership, reachability, leaf ordering, non-overlapping stored offsets, and equality with the global sorted entry array. Missing, extra, shared, cyclic, or incorrectly leveled pages are rejected.

The index still uses fixed-width chunk IDs, stored offsets, stored lengths, and plain lengths. Raw and compressed stores share the same key order and fanout; only stored offsets and lengths differ.

## Scale test

The test corpus creates 8,485 unique chunks, enough to require 102 leaf pages. V2 builds two internal pages above those leaves and a two-entry root. A batch targeting the first leaf, the final leaf in the first internal page, and the final leaf in the second internal page touches six pages total: one root, two internal pages, and three leaves.

This specifically crosses the V1 single-root boundary. It proves the in-memory traversal handles multiple levels; it does not establish production-scale throughput or durability.

## Benchmark and reproduction

The existing BenchmarkChunkIndexRangeLookup measures the mutation corpus and reports:
- index pages read per batch;
- index bytes read (4 KiB per page);
- binary-search record comparisons;
- chunk IDs looked up.

From sdk/go:

~~~sh
go test ./storagebench
go test -run '^$' -bench '^BenchmarkChunkIndexRangeLookup$' -benchtime=1x -benchmem -count=1 ./storagebench
~~~

## Limits

- This is a sorted-page tree model, not a B-tree implementation with sibling links, split/merge, rebalancing, WAL, or crash recovery.
- It builds the entire index in memory and assigns deterministic offsets. Page serialization exists, but no disk I/O, WAL, or crash recovery exists.
- Root and internal pages are charged once per batch. Cache residency and repeated requests are not modeled.
- It indexes chunks only. Object manifests, version roots, and lifecycle records need separate authenticated lookup paths.
- The page-ID and maximum-level bounds remain explicit implementation limits.

## Next gates

1. Serialize pages with checksums and explicit endianness/versioning.
2. Add copy-on-write updates or a WAL-backed mutable index; test crash consistency.
3. Compare this layout against a mature B-tree and an LSM index under insert/update and cold random lookup.
4. Measure index build time, memory, write amplification, compaction, and cold-cache p50/p95/p99 reads.
5. Test a much larger corpus and captured chain data before selecting the data structure.
