# Cross-generation archive write-amplification experiment

**Status:** Measurement harness added; results are pending CI execution. This is a local filesystem byte-accounting experiment, not a device-level write-amplification measurement.

## Question

When a logical object changes slightly, how much data does the immutable archive writer materialize for the replacement generation? How much of the old generation's payload and index metadata is byte-identical and therefore a candidate for reuse in a future shared immutable object store?

## Workload and strategies

The harness reuses deterministic mutation corpus v1 and its digest. It measures all four fixtures:

- shifted logical regions with a 173-byte insertion;
- sparse partial record updates across 64-record pages;
- a small set of changed leaves in repeated state subtrees;
- mixed object sizes with partial field updates.

Each before/after pair is independently chunked using fixed 4 KiB, fixed 16 KiB, CDC average 2 KiB, CDC average 4 KiB, CDC average 8 KiB, and schema-aware 4 KiB strategies. The before generation is written, followed by the after generation in the same archive directory.

## Metrics and definitions

- **changed-B/op:** changed logical bytes. Equal-length objects count byte positions that differ. For unequal lengths, the harness strips the longest common prefix and suffix and counts the remaining before/after windows; this makes the insertion fixture count the inserted region rather than every byte shifted after it.
- **old-payload-B/op / new-payload-B/op:** sum of unique chunk payload lengths in each generation after within-generation content-ID deduplication.
- **reusable-payload-B/op:** bytes whose chunk IDs exist in both generations and whose bytes compare equal. This is the payload opportunity available to a cross-generation shared chunk store; the current writer does not exploit it.
- **reusable-index-B/op:** root/page file bytes with identical filenames and byte-identical contents in both generations. This is a conservative index-metadata reuse opportunity, not a claim that page IDs alone are stable content addresses.
- **payload-write-B/op:** actual chunks.dat file length materialized in the new generation.
- **index-write-B/op:** root plus all index-page file lengths materialized in the new generation.
- **head-write-B/op:** encoded archive HEAD size written to the temporary HEAD file before atomic replacement.
- **new-generation-write-B/op:** new generation file lengths plus HEAD bytes.
- **retained-old-generation-B/op:** prior generation file lengths still present after publishing the new HEAD; this is retained storage, not incremental write cost.
- **write-amp-x:** new-generation-write-B divided by changed-B.

The accounting is checked against generated files: payload write bytes must equal the new generation's unique payload bytes, and generation bytes must equal payload plus root/page metadata.

## Interpretation limits

This harness measures bytes submitted as regular files by the current implementation. It does not measure physical NAND/SSD writes, filesystem journal traffic, copy-on-write metadata, allocation block rounding, writeback coalescing, controller amplification, or directory metadata. It must not be reported as device write amplification.

The current immutable-generation writer writes a complete new chunks.dat and complete root/page set for every distinct generation, even when payload chunks or index pages are identical to the prior generation. The reusable-byte metrics quantify candidates for future cross-generation sharing; they do not imply reuse is implemented.

The next architecture experiment should prototype content-addressed immutable chunk objects plus generation-local manifests/index roots. It must preserve atomic HEAD publication, process-crash behavior, pinned-reader leases, and GC reachability. Compare its exact file-byte accounting against this baseline before choosing a storage layout.

## Reproduction

From sdk/go:

~~~sh
go test -run '^TestArchiveCrossGenerationWriteAmplificationAccounting$' -count=1 ./storagebench
go test -run '^$' -bench '^BenchmarkArchiveCrossGenerationWriteAmplification$' -benchtime=1x -benchmem -count=1 ./storagebench
~~~

The benchmark logs MutationCorpusVersion and MutationCorpusDigest; retain those with all reported measurements.