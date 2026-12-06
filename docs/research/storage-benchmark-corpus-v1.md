# Storage Benchmark Corpus V1

**Status:** Experimental benchmark fixture, not a representative chain-data claim.
**Version:** `solvernet-storage-corpus-v1`

## Purpose

The SDK now has a deterministic synthetic corpus so storage experiments can be repeated and compared without silently changing inputs. It is a harness, not evidence that these fixtures match any production chain's data distribution. Captured, legally usable chain datasets must be added as separately versioned corpora before making production sizing claims.

## Fixture inventory

| Class | Construction | Intended pressure |
|---|---|---|
| `canonical-records` | Fixed 96-byte records with sequential heights, repeated commitments, and small categorical fields | Repeated fixed structure and low-entropy metadata |
| `state-deltas` | Fixed-width key/op/value tuples with bounded key locality | Sparse updates and repeated key space |
| `receipts-and-logs` | Sequential indices, bounded topics/values, repeated event signature | Structured event data |
| `witness-like` | Seeded deterministic pseudorandom bytes | High-entropy binary baseline |
| `payload-text` | Repeated protocol vocabulary | Highly compressible payload baseline |
| `opaque-ciphertext` | Separately seeded pseudorandom bytes | Approximation of incompressible encrypted data |

The last two high-entropy fixtures are deliberately pseudorandom. They are not encryption outputs and make no cryptographic claim.

## Reproduction

From `sdk/go`:

```sh
go test ./storagebench
go test -run '^$' -bench BenchmarkCompressionBaselines -benchmem ./storagebench
```

The test suite verifies deterministic generation, fixture separation, and that the corpus digest binds fixture order and bytes. `CorpusDigest` includes the corpus version, each class label, each byte length, and each fixture's bytes.

## Interpretation rules

- Report every class separately. Do not publish only a weighted aggregate.
- Keep the corpus version and digest beside every result.
- Distinguish raw-copy throughput from compression throughput.
- Report stored bytes and stored/input ratio per class; benchmark output is not a complete storage-system measurement.
- This first baseline uses Go's standard-library DEFLATE implementation at speed, default, and maximum compression levels. It is a comparison baseline, not a codec selection.
- Compression ratios do not include indexes, manifests, chunking, checksums, object headers, filesystem allocation, replication, or proof overhead.
- The benchmark does not measure random reads, write amplification, crash recovery, decompression limits, or pruning. Those require separate workloads and correctness tests.
- Synthetic data can systematically overstate or understate compression. No deployment decision should be based on it alone.

## Next corpus gates

1. Add a captured public-chain corpus with a reproducible acquisition script, source block range, license/terms review, and immutable digest.
2. Separate raw object encoding, structural deduplication, delta encoding, and codec compression into independent benchmark stages.
3. Add random-access and partial-range reconstruction measurements.
4. Measure peak memory, allocations, CPU, p50/p95/p99 latency, and worst-case decompression behavior.
5. Add crash-injected durable-store tests before reporting end-to-end write or recovery performance.
