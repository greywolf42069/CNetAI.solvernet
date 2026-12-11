# Chunk Index Results V1

**Status:** Synthetic one-iteration page-accounting benchmark; not measured device I/O.
**CI run:** 47724149024 (SolverNet Go SDK, push)
**Source commit:** fb13d622f854a3c1c19b161f74ea0572f93341ac
**Toolchain:** Go 1.25.0, linux/amd64, AMD EPYC 7763 64-Core Processor
**Benchmark:** BenchmarkChunkIndexRangeLookup, benchtime=1x, count=1
**Request:** IDs for the same 256-byte midpoint range used by Random-Range Reconstruction V1.

## Index page measurements

The model charges one 4 KiB root/fence page per batch and one 4 KiB leaf page for each distinct leaf touched. For these fixtures, the cold-batch lookup cost was:

| Workload | Strategy | Chunk IDs looked up | Index pages | Index bytes |
|---|---|---:|---:|---:|
| shifted-regions | fixed 4 KiB | 1 | 2 | 8,192 |
| shifted-regions | CDC 4 KiB | 1 | 2 | 8,192 |
| shifted-regions | schema 4 KiB | 2 | 2 | 8,192 |
| partial-record-updates | fixed 4 KiB | 1 | 2 | 8,192 |
| partial-record-updates | CDC 4 KiB | 1 | 2 | 8,192 |
| partial-record-updates | schema 4 KiB | 1 | 2 | 8,192 |
| repeated-state-subtrees | fixed 4 KiB | 1 | 2 | 8,192 |
| repeated-state-subtrees | CDC 4 KiB | 1 | 2 | 8,192 |
| repeated-state-subtrees | schema 4 KiB | 1 | 2 | 8,192 |
| object-size-distribution | fixed 4 KiB | 2 | 3 | 12,288 |
| object-size-distribution | CDC 4 KiB | 1 | 2 | 8,192 |
| object-size-distribution | schema 4 KiB | 1 | 2 | 8,192 |

Raw and DEFLATE indexes have the same page counts because the record count and key ordering are unchanged; compression changes stored offsets and lengths, not index fanout.

## Modeled cold-batch total

The following adds index-page bytes to stored chunk bytes from Random-Range Results V1. This is a model of one cold batch, not a measured disk transaction.

| Workload | Strategy | Raw total bytes | Per-chunk DEFLATE total bytes |
|---|---|---:|---:|
| shifted-regions | fixed 4 KiB | 12,288 | 12,298 |
| shifted-regions | CDC 4 KiB | 17,106 | 17,116 |
| shifted-regions | schema 4 KiB | 16,384 | 16,404 |
| partial-record-updates | fixed 4 KiB | 12,288 | 10,024 |
| partial-record-updates | CDC 4 KiB | 17,832 | 12,374 |
| partial-record-updates | schema 4 KiB | 12,288 | 10,024 |
| repeated-state-subtrees | fixed 4 KiB | 12,288 | 12,298 |
| repeated-state-subtrees | CDC 4 KiB | 13,254 | 13,264 |
| repeated-state-subtrees | schema 4 KiB | 12,288 | 12,298 |
| object-size-distribution | fixed 4 KiB | 20,480 | 20,500 |
| object-size-distribution | CDC 4 KiB | 15,146 | 15,156 |
| object-size-distribution | schema 4 KiB | 12,288 | 12,298 |

## Findings

1. **The index can dominate a small range read.** The modeled cold batch pays 8–12 KiB of index pages for a 256-byte request, before chunk payload I/O.
2. **The root page is a cache target.** The model charges it once per batch. If it remains resident across requests, the steady-state page bill can fall by 4 KiB per request; this is not yet a measured cache result.
3. **Chunk strategy and index fanout interact.** The mixed-size fixed-chunk request touches two leaf pages, while CDC and schema-aware requests touch one. The index therefore adds 4 KiB for that fixed-chunk lookup.
4. **Compression does not reduce index page count.** It changes storage offsets and stored lengths, but this fixed-width key/location layout retains the same fanout.
5. **The V1 single-root limit is too small for a real chain.** One root page can address 102 leaf pages × 85 entries = 8,670 unique chunks. At 4 KiB per chunk this is only about 33.9 MiB of unique chunk payload. The next revision must add internal levels rather than carry this limit forward.

## Limits

- One benchmark iteration; timing and CPU figures are not statistically useful.
- The page reads are accounting units, not actual device I/O.
- The model assumes one root page per batch and deduplicates leaf pages touched by that batch.
- No manifest/object-ID lookup, filesystem, cache, readahead, concurrent requests, index updates, compaction, replication, or proof data is included.
- Synthetic fixtures do not represent chain-wide unique chunk distributions.

## Next experiment

Implement a multi-level paged index with 4 KiB internal pages and 102 child fences per page. Keep the same leaf record format, then measure root/internal/leaf pages touched for the current fixtures and a much larger synthetic corpus. After that, compare a durable B-tree or LSM implementation under cold-cache random I/O and update workloads.
