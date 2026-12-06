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

## Mutation workload corpus V1

`sdk/go/storagebench/mutation.go` adds a separate deterministic before/after corpus, versioned as \`solvernet-storage-mutation-corpus-v1\`. \`MutationCorpusDigest\` binds fixture names, both object byte streams, segment kinds, and segment lengths. It deliberately exercises update shapes that the original exact-duplicate and one-byte-prefix tests did not cover:

| Fixture | Construction | Intended pressure |
|---|---|---|
| \`shifted-regions\` | Four 128 KiB regions with a 173-byte inserted region | Shifted suffixes and resynchronization |
| \`partial-record-updates\` | 4,096 96-byte records; sparse single-field changes | Small updates inside a large serialized stream |
| \`repeated-state-subtrees\` | 128 independently framed 4 KiB subtrees; four subtrees receive sparse leaf changes | Repeated subtree identity and localized state churn |
| \`object-size-distribution\` | 192 independently framed objects drawn from 96 B through 64 KiB; 10% receive a one-byte field mutation | Mixed object sizes and partial object updates |

The comparative benchmark is \`BenchmarkMutationWorkloads\`. It reports each fixture separately across:
- raw pair and whole-object DEFLATE baselines;
- fixed chunks at 4 KiB and 16 KiB;
- CDC at 2 KiB, 4 KiB, and 8 KiB average targets;
- schema-aware 4 KiB segmentation, where caller-provided logical segments are never crossed by a chunk.

For chunked strategies, duplicate elimination is performed across the before/after pair, then DEFLATE is applied independently to unique chunk bytes and each encoded manifest. Metrics include original bytes, unique chunk bytes, manifest bytes, compressed bytes, chunk references, and deduplicated bytes. Whole-object DEFLATE is reported separately because it has no chunk manifest or cross-version deduplication. These are benchmark accounting metrics, not a complete storage bill: indexes, allocator/filesystem overhead, replication, proof material, and availability costs are excluded.

Schema-aware segmentation is only as good as the caller's segment boundaries. This prototype accepts boundaries from a fixture encoder; it does not infer Ethereum object schemas, prove semantic equivalence, or define a canonical payload format. Exact reconstruction and chunk integrity are tested, but no persistent store, authenticated availability, or production claim is implied.

Reproduce from \`sdk/go\`:

\`\`\`sh
go test ./storagebench
go test -run '^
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
 -bench '^BenchmarkMutationWorkloads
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
 -benchtime=1x -benchmem ./storagebench
\`\`\`

Record the mutation corpus version and \`MutationCorpusDigest(BuildMutationCorpus())\` with benchmark output. Keep each workload/strategy row separate; do not choose a weighted aggregate until weights come from a sourced chain-data distribution.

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
