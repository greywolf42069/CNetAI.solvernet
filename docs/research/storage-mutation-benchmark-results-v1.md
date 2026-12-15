# Storage Mutation Benchmark Results V1

**Status:** Measured synthetic benchmark smoke run; not a production sizing result.
**Source commit:** b6e6f8c122a8dc55416de4ed09264b5e148d61a7
**CI run:** 47714070091 (SolverNet Go SDK, push)
**Toolchain:** Go 1.25.0, linux/amd64, AMD EPYC 7763
**Benchmark:** BenchmarkMutationWorkloads, benchtime=1x
**Corpus:** solvernet-storage-mutation-corpus-v1
**Corpus digest:** bd7caff6d6a35764903295346b1888bd9e2a255d5aceddb60d4944d0d8cffcec

## Stored-byte results

The values below are the benchmark's stored-B/op metric. For chunked strategies this includes DEFLATE-compressed unique chunk bytes plus independently compressed manifest bytes. Whole-flate is the two separately compressed complete objects. Raw-pair is the uncompressed before/after pair.

| Workload | Raw pair | Whole-object DEFLATE | Fixed 4 KiB | Fixed 16 KiB | CDC 2 KiB | CDC 4 KiB | CDC 8 KiB | Schema-aware 4 KiB |
|---|---:|---:|---:|---:|---:|---:|---:|
| shifted-regions | 1,048,749 | 1,049,084 | 535,221 | 542,647 | 279,676 | 292,950 | 297,911 | **267,578** |
| partial-record-updates | 786,432 | 329,543 | 262,333 | 337,769 | 267,589 | 305,686 | 315,373 | **257,410** |
| repeated-state-subtrees | 1,048,576 | 531,051 | **283,788** | 301,770 | 460,279 | 465,636 | 438,998 | 283,954 |
| object-size-distribution | 1,539,264 | 1,437,576 | 858,445 | 1,074,608 | 859,595 | 913,498 | 1,047,366 | **825,130** |

## What this run actually says

1. The best tested chunked representation (including compressed manifests) beats whole-object DEFLATE in all four synthetic before/after pairs. Not every chunk-size profile does; for example, fixed 16 KiB loses to whole-object DEFLATE on the partial-record workload. This is an observation about this corpus only.
2. CDC's best tested profile varies by workload. The 2 KiB average target leads the CDC profiles in three cases, while the 8 KiB profile is best for the repeated-subtree case. No single CDC profile dominates.
3. Caller-supplied schema boundaries perform best in three workloads, but not by a decisive margin over fixed chunks for repeated subtrees: fixed 4 KiB stores 283,788 bytes versus 283,954 for schema-aware segmentation. That 166-byte difference is smaller than the benchmark's broader omitted-storage costs.
4. Repeated 4 KiB subtrees strongly favor preserving their natural boundaries. The CDC profiles split some of those structures and lose cross-version reuse.
5. The schema-aware partial-update fixture now groups 4,096 records into 64-record pages. This avoids a deliberately pathological one-chunk-per-record representation while still preserving page boundaries.

## Limits and next experiment

- The run uses one benchmark iteration per subtest. Its latency, throughput, allocation, and CPU figures are smoke measurements, not statistically stable performance estimates.
- The fixtures are deterministic synthetic bytes, not captured chain history. They do not establish real Ethereum object-size or update-frequency distributions.
- Compression is standard-library DEFLATE applied independently to unique chunks and manifests. No production codec has been selected.
- Stored-byte accounting omits indexes, object headers, filesystem allocation, replication, authenticated proofs, availability/repair costs, and random-read amplification.
- The schema-aware encoder is supplied by the fixture. It does not infer or authenticate semantic schemas.
- The chunkers reconstruct exact bytes, but no durable publication, authenticated manifest root, or availability protocol is implemented.

Next: run repeated benchmarks with count-based statistics, add random-range reconstruction and update amplification, and obtain a legally usable captured-chain corpus with immutable provenance. Keep the fixed/CDC/schema-aware comparisons separate by object class; do not select a global strategy from these synthetic weights.
