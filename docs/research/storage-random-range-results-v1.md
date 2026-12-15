# Random-Range Reconstruction Results V1

**Status:** Successful synthetic benchmark smoke run; not a production performance result.
**CI run:** 47723881093 (SolverNet Go SDK, push)
**Workflow commit:** 75d257cc593d7153656fdb6f3e392e0af63413b0
**Toolchain:** Go 1.25.0, linux/amd64, AMD EPYC 9V74 80-Core Processor
**Benchmark:** BenchmarkRandomRangeReconstruction, benchtime=1x, count=1
**Request:** 256 bytes at the midpoint of each after-object.

## Measurements

The benchmark reports stored chunk bytes read, chunk references touched, and bytes decompressed. For raw readers, stored bytes are the uncompressed chunk payload and decompressed bytes are zero. For DEFLATE readers, stored bytes are compressed payload and decompressed bytes are the full expanded chunk payloads. Read amplification is stored chunk bytes divided by the 256 requested bytes.

### Shifted regions

Full object: 524,461 bytes.

| Strategy | Stored bytes read | Chunks | Decompressed bytes | Stored read amplification |
|---|---:|---:|---:|---:|
| Fixed 4 KiB | 4,096 | 1 | 0 | 16.00× |
| CDC 4 KiB | 8,914 | 1 | 0 | 34.82× |
| Schema 4 KiB | 8,192 | 2 | 0 | 32.00× |
| Fixed 4 KiB + DEFLATE | 4,106 | 1 | 4,096 | 16.04× |
| CDC 4 KiB + DEFLATE | 8,924 | 1 | 8,914 | 34.86× |
| Schema 4 KiB + DEFLATE | 8,212 | 2 | 8,192 | 32.08× |

### Partial record updates

Full object: 393,216 bytes.

| Strategy | Stored bytes read | Chunks | Decompressed bytes | Stored read amplification |
|---|---:|---:|---:|---:|
| Fixed 4 KiB | 4,096 | 1 | 0 | 16.00× |
| CDC 4 KiB | 9,640 | 1 | 0 | 37.66× |
| Schema 4 KiB | 4,096 | 1 | 0 | 16.00× |
| Fixed 4 KiB + DEFLATE | 1,832 | 1 | 4,096 | 7.16× |
| CDC 4 KiB + DEFLATE | 4,182 | 1 | 9,640 | 16.34× |
| Schema 4 KiB + DEFLATE | 1,832 | 1 | 4,096 | 7.16× |

### Repeated state subtrees

Full object: 524,288 bytes.

| Strategy | Stored bytes read | Chunks | Decompressed bytes | Stored read amplification |
|---|---:|---:|---:|---:|
| Fixed 4 KiB | 4,096 | 1 | 0 | 16.00× |
| CDC 4 KiB | 5,062 | 1 | 0 | 19.77× |
| Schema 4 KiB | 4,096 | 1 | 0 | 16.00× |
| Fixed 4 KiB + DEFLATE | 4,106 | 1 | 4,096 | 16.04× |
| CDC 4 KiB + DEFLATE | 5,072 | 1 | 5,062 | 19.81× |
| Schema 4 KiB + DEFLATE | 4,106 | 1 | 4,096 | 16.04× |

### Mixed object-size distribution

Full object: 769,632 bytes.

| Strategy | Stored bytes read | Chunks | Decompressed bytes | Stored read amplification |
|---|---:|---:|---:|---:|
| Fixed 4 KiB | 8,192 | 2 | 0 | 32.00× |
| CDC 4 KiB | 6,954 | 1 | 0 | 27.16× |
| Schema 4 KiB | 4,096 | 1 | 0 | 16.00× |
| Fixed 4 KiB + DEFLATE | 8,212 | 2 | 8,192 | 32.08× |
| CDC 4 KiB + DEFLATE | 6,964 | 1 | 6,954 | 27.20× |
| Schema 4 KiB + DEFLATE | 4,106 | 1 | 4,096 | 16.04× |

## Findings

1. **All three strategies avoid full-object reads.** In these fixtures, 256 requested bytes required between 4,096 and 9,640 raw chunk bytes, versus 393,216–769,632 bytes for the complete object. The largest observed raw read amplification was 37.66×, still far below full-object retrieval.
2. **Schema-aware segmentation helps when the range maps cleanly to one logical segment.** It fetched 4 KiB for the mixed-size fixture, compared with 8 KiB for fixed chunking and 6,954 bytes for CDC. This depends on caller-supplied segment boundaries and is not a universal result.
3. **CDC is not automatically a random-read optimization.** It fetched the most bytes in three of four fixtures. Variable boundaries can make a small range pay for a larger chunk.
4. **DEFLATE only helped materially on the structured partial-record fixture.** It reduced stored bytes for that range from 4,096 to 1,832, but still expanded the complete 4 KiB chunk. On pseudorandom fixtures, compression added a small amount of framing overhead and did not reduce I/O.
5. **Compression does not reduce decompression granularity.** The current independent-per-chunk codec must expand the whole selected chunk even when the caller asks for only 256 bytes.

## Limits

- Each subbenchmark ran once. Timing, throughput, allocations, and CPU results are smoke data only; do not rank strategies by these timings.
- Fixtures are deterministic synthetic data, not captured chain history.
- The in-memory store has no index-page accounting, filesystem/device I/O, cold cache, network fetch, parallel retrieval, replication, or proof verification.
- The benchmark excludes manifest bytes. CDC and schema readers currently walk manifest metadata in memory; this traversal cost is visible in CPU timing but not charged as storage I/O.
- DEFLATE is a measurement baseline, not a codec selection.
- The results do not define protocol formats or authenticated availability.

## Next experiment

Add a durable index and storage backend, then measure cold-cache range reads with manifest/index bytes, device I/O, p50/p95/p99 latency, and write amplification. Separately test subchunk compression or independently addressable compression frames to reduce the 4–16 KiB expansion penalty. Add a captured public-chain corpus before choosing chunk sizes or segment schemas.
