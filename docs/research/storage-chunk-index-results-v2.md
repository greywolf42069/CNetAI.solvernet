# Chunk Index Results V2

**Status:** Multi-level tree tests and benchmark smoke passed; page counts are logical accounting, not disk I/O.
**CI run:** 47724406630 (SolverNet Go SDK, push)
**Workflow commit:** b42cb6af245b7aca2dfd5bbc34026a019554cff2
**Toolchain:** Go 1.25.0, linux/amd64, AMD EPYC 7763 64-Core Processor

## Correctness and scale evidence

The uncached Go test suite, race tests, vet, mutation benchmark smoke, random-range benchmark smoke, chunk-index benchmark smoke, and standard-library-only dependency check all passed.

The page-format suite also passed: complete root/internal/leaf round trips, strict fixed-size framing, checksum and padding rejection, invalid ordering and self-reference rejection, full-tree validation, missing/extra page rejection, and fuzz-seed execution. CI run 47724837744 includes all of these gates.

The new multi-level test builds 8,485 unique chunks:
- 102 leaf pages;
- 2 internal pages;
- 2 root fences;
- one batch querying three deliberately separated leaves touches 1 root + 2 internal + 3 leaf pages = 6 pages, or 24,576 modeled index bytes.

This crosses the V1 single-root boundary. The index no longer rejects the corpus merely because the root cannot directly name all leaves.

## Current mutation-corpus benchmark

The current random-range fixture corpus is much smaller than the scale test, so its lookup paths generally remain root + leaf:
- 2 pages / 8,192 bytes for most 256-byte midpoint lookups;
- 3 pages / 12,288 bytes when the fixed-chunk range crosses two leaf pages in the mixed-size fixture.

Raw and DEFLATE index variants retain the same page counts. Compression changes stored offsets and lengths, not the key order or fanout.

See [Chunk Index Results V1](storage-chunk-index-results-v1.md) for the full per-fixture V1 page and combined-I/O tables. Those measurements remain valid as the small-corpus baseline because the multi-level tree preserves the same leaf record layout and lookup semantics.

## What this proves — and does not

- It proves sorted multi-level traversal and batched page deduplication beyond the former 8,670-entry limit.
- It does not prove disk performance, B-tree split/merge behavior, WAL correctness, concurrent writer safety, crash recovery, or large-corpus build efficiency.
- The page count is a logical cold-batch accounting model. No physical 4 KiB reads were performed.
- The single-root limit is gone, but 32-bit page IDs and an explicit maximum tree depth remain implementation bounds.

## Next gate

Serialize root, internal, and leaf pages with explicit versioning, checksums, and strict decoders. Then add copy-on-write or WAL-backed durable updates and crash-injection tests before benchmarking a real on-disk B-tree or LSM alternative.
