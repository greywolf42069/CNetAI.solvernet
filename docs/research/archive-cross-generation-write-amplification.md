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

## First measured baseline

Linux GitHub Actions run 47910899976 completed the accounting test and one-iteration benchmark smoke on commit b8fa2e9. The mutation corpus was v1 with digest:

`bd7caff6d6a35764903295346b1888bd9e2a255d5aceddb60d4944d0d8cffcec`

Across the six chunking strategies, the first-pass ranges were:

| Fixture | Changed logical bytes | New-generation file bytes incl. HEAD | File-byte write amplification |
|---|---:|---:|---:|
| shifted regions | 173 B | 270,645–418,101 B | 1,564–2,417× |
| partial record updates | 43 B | 401,544–405,640 B | 9,338–9,433× |
| repeated state subtrees | 16 B | 286,856–532,616 B | 17,928–33,288× |
| object-size distribution | 20 B | 777,960–790,248 B | 38,898–39,512× |

Reusable payload candidates were material in most configurations: 131,072–266,418 B for shifted regions, 0–239,616 B for partial records, 262,144–458,752 B for repeated subtrees, and 442,368–738,400 B for the object-size fixture. Reusable index metadata was small (0–4,096 B) in this first workload.

**Interpretation:** the current generation writer is rewriting hundreds of KiB to roughly 0.8 MiB for logical changes of 16–173 bytes in these synthetic fixtures. This is strong evidence to prototype cross-generation immutable chunk sharing. It is not evidence that a production chain workload has the same mutation distribution, nor does it establish an SSD-level write-amplification ratio.

These are single-iteration benchmark-smoke observations, not statistically stable latency measurements. The byte-accounting assertions are deterministic; timing and allocation columns should not be used for comparative performance claims until repeated controlled runs.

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