# Random-Range Reconstruction V1

**Status:** Experimental SDK primitive and synthetic benchmark. Not a protocol format or production storage claim.

## Question

Can a caller retrieve a byte range from an immutable historical object without fetching every chunk in that object? This is a distinct property from full-object reconstructability. The range reader must verify every returned byte against its content-addressed chunk ID, while not requiring unrelated chunks to be present.

## Implemented readers

- `ReadFixedRange`: fixed-size manifest; computes the first and last intersecting chunk from the requested byte interval.
- `ReadCDCRange`: content-defined manifest; walks authenticated chunk lengths to find intersecting variable-size chunks.
- `ReadSchemaRange`: schema-aware manifest; addresses the concatenation of logical segments and fetches only intersecting segment chunks.

All readers validate range bounds and manifest layout before chunk lookup, verify fetched chunk lengths and SHA-256 content IDs, and return the exact requested byte sequence. `RangeRead` reports returned bytes, chunks fetched, and raw chunk bytes fetched. A missing unrelated chunk must not prevent a range read; a missing or corrupt intersecting chunk must fail closed.

The raw readers operate on uncompressed chunks. A second experimental path now models compressed-at-rest chunks with independent DEFLATE streams: `CompressChunkStore` deduplicates and compresses unique chunk payloads, while the three `*RangeCompressed` readers fetch and decompress only intersecting chunks. Decompression is bounded to the manifest-declared chunk length plus one byte, preventing an oversized expansion from being accepted. `BytesFetched` reports stored chunk bytes read (raw for uncompressed readers, compressed for DEFLATE readers); `BytesDecompressed` reports expanded chunk bytes for compressed readers. This remains an in-memory model, not durable storage. Index lookup, network round trips, cache behavior, and storage-device I/O remain unmeasured.

## Tests and benchmark

`range_test.go` checks deterministic ranges against the original byte stream across all mutation corpus fixtures, including empty, tiny, cross-boundary, middle, tail, and whole-object ranges. It also tests missing unrelated chunks, missing/corrupt relevant chunks, and invalid bounds.

`BenchmarkRandomRangeReconstruction` measures a 256-byte midpoint read for each workload and strategy, both uncompressed and with per-chunk DEFLATE. It reports:
- `requested-B/op`: requested logical bytes;
- `stored-chunk-B/op`: bytes fetched from the chunk store (raw or compressed);\n- `decompressed-B/op`: uncompressed bytes produced by compressed reads;
- `chunks/op`: number of chunks fetched.

The benchmark is a synthetic CPU/memory smoke test. It does not include manifest bytes, index pages, compression, I/O latency, or proofs. The full-object baseline is represented by the original object length and should be added to any report as the bytes-read upper bound.

Reproduce from `sdk/go`:

~~~sh
go test ./storagebench
go test -run '^$' -bench '^BenchmarkRandomRangeReconstruction$' -benchtime=1x -benchmem ./storagebench
~~~

## Interpretation rules

- Compare bytes fetched against the full object size; do not compare only requested bytes.
- Report chunks fetched as well as bytes fetched: a small request may cross multiple chunks.
- Keep each fixture separate. Object shape and segment boundaries determine locality.
- Do not infer production read amplification from synthetic fixtures.
- A chunk hash proves returned bytes match a committed chunk identifier; it does not prove the manifest itself is authenticated or available.
- The current schema reader relies on caller-supplied segment boundaries and a trusted in-memory manifest.
- No range-read behavior is a protocol guarantee until manifest authentication, index format, persistence, and availability semantics are specified.

## Next gates

1. Add compressed-at-rest chunks and measure compressed bytes fetched plus decompressed bytes.
2. Add an index structure and account for index pages/bytes touched.
3. Add durable-store and cold-cache benchmarks with random I/O and p50/p95/p99 latency.
4. Test adversarial manifests, range amplification, and bounded decompression.
5. Repeat measurements statistically and add a captured chain corpus before selecting a strategy.
