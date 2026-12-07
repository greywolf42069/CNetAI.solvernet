# SolverNet Go SDK (prototype)

This module is intentionally independent from `prototypes/mpt-go`. The MPT adapter currently has a comparatively large dependency graph; the chain SDK must not inherit it.

## Current scope

The prototype implements:
- deterministic, domain-separated canonical journal records and an in-memory append validator;
- an experimental V1 immutable-object envelope with strict framing, bounded decoding, typed IDs, and fuzz coverage;
- a deterministic synthetic storage benchmark corpus with per-class DEFLATE baselines;
- experimental fixed-chunk and content-defined chunking baselines with content-addressed deduplication and reconstruction;
- experimental fixed, CDC, and schema-aware random-range readers, including bounded per-chunk DEFLATE reads, that verify only intersecting chunks;
- a multi-level chunk index with checksummed fixed-size pages and an immutable local snapshot store with atomic HEAD publication;
- an immutable raw chunk-payload archive bound to its index generation, with disk-backed fixed, CDC, and schema-aware range reconstruction;\n- leased archive snapshot handles and online-safe generation GC using shared reader leases and an exclusive publication/GC lock.

The object envelope is a draft research format, not a frozen network protocol. Type-specific payload schemas remain incomplete.

It currently does **not** implement:
- consensus or finality;
- a general durable journal/object store or production crash-recovery protocol (the index store remains single-writer; archive reader leases and GC are local Unix-only prototypes);
- transaction execution or a VM;
- peer networking or synchronization;
- authenticated state proofs;
- a canonical SOLVER ledger, token, bridge, or asset custody;
- production migration verification;
- encryption, key management, availability proofs, or authenticated pruning.

A record/object hash is not proof of consensus acceptance, execution validity, or data availability. A non-zero transition digest is only a commitment to a separately defined transition manifest.

## Run tests

```sh
cd sdk/go
go test ./...
go test -race ./...
go vet ./...
```

The module currently uses only the Go standard library. Dependency and resource budgets will be measured in CI rather than asserted without evidence.

## Next implementation gates

1. Add process-termination and filesystem-fault tests for the chunk archive, then validate fsync/rename semantics on Linux and macOS.
2. Add filesystem-fault/power-loss injection and migrate all long-lived archive readers to the lease-aware snapshot handle; the legacy path-based prune API remains quiescent/offline only.
3. Measure cold-cache ReadAt latency, index-page read amplification, archive creation cost, and write amplification.
4. Specify canonical payload schemas for checkpoint, epoch, evidence, and instance manifests.
5. Add authenticated checkpoint/accumulator candidates and compare proof/retention costs.
6. Extend the synthetic benchmark corpus with captured public-chain data, then benchmark compression per object class against raw and standard-codec baselines. See [Storage Benchmark Corpus V1](../../docs/research/storage-benchmark-corpus-v1.md), [Mutation Benchmark Results V1](../../docs/research/storage-mutation-benchmark-results-v1.md), [Random-Range Reconstruction V1](../../docs/research/storage-random-range-reconstruction-v1.md), [Random-Range Results V1](../../docs/research/storage-random-range-results-v1.md), [Chunk Index Experiment V1](../../docs/research/storage-chunk-index-v1.md), [Chunk Index Experiment V2](../../docs/research/storage-chunk-index-v2.md), [Chunk Index Results V2](../../docs/research/storage-chunk-index-results-v2.md), [Index Snapshot Store V1](../../docs/research/storage-index-snapshot-store-v1.md), [Raw Chunk Archive V1](../../docs/research/storage-chunk-archive-v1.md), [Chunk Index Results V1](../../docs/research/storage-chunk-index-results-v1.md), [Fixed-Chunk Deduplication](../../docs/research/structural-deduplication-fixed-chunks.md), [Content-Defined Chunking](../../docs/research/structural-deduplication-content-defined-chunks.md), and [Historical State Lifecycle](../../docs/research/historical-state-lifecycle-and-terminal-recovery.md).
7. Add deterministic replay fixtures across supported Go versions and architectures.
8. Add a minimal local-chain CLI only after the history/state/storage boundary is reviewed.
9. Keep consensus, networking, cryptography, and SOLVER asset settlement as separately reviewed modules.
