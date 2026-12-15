# Structural Deduplication Prototype: Fixed-Chunk Baseline

**Status:** Experimental SDK benchmark primitive; not a protocol format or production store.
**Date:** 2026-12-06

## What is implemented

`sdk/go/storagebench/chunk.go` provides:
- deterministic fixed-size chunking;
- SHA-256 content IDs with a dedicated `SOLVERNET/CHUNK/V1\0` domain;
- ordered manifests binding total byte length, chunk size, and chunk IDs;
- cross-manifest chunk deduplication;
- reconstruction that checks chunk presence, content IDs, exact chunk lengths, order, and total length, with a caller-supplied maximum output size;
- a deterministic manifest byte encoding for benchmark experiments, plus a strict decoder with caller-supplied chunk-count and object-size limits;
- per-corpus-class cross-object dedup benchmarks reporting unique bytes, manifest bytes, duplicate bytes eliminated, and chunk-reference counts.

The prototype is intentionally backend-free. It does not persist chunks, publish manifests atomically, implement garbage collection, provide availability, or prove consensus validity.

## Why fixed chunks first

Fixed chunking is a simple control experiment with deterministic boundaries and low implementation complexity. It also has a known weakness: inserting bytes near the beginning shifts subsequent boundaries and can destroy reuse. This is useful as a baseline against which content-defined chunking, schema-aware segmentation, and state-subtree reuse can be measured.

Do not treat the current implementation as the final chunking algorithm.

## Security and correctness boundaries

- A chunk ID establishes an integrity check for retrieved bytes, not availability or validity.
- The manifest order and total length are necessary to reconstruct the original byte stream.
- Reconstruction rejects missing chunks, altered bytes, invalid lengths, inconsistent chunk counts, and outputs exceeding the caller's byte limit.
- Deduplication re-hashes caller-supplied chunk bytes before accepting them.
- The manifest encoding is a benchmark representation only. It is not yet the typed protocol PayloadManifest schema.
- There is no authenticated manifest root, signature, consensus acceptance, storage lease, or repair protocol.
- Fixed chunk size and object length are public metadata in this prototype.

## Required comparative experiment

Compare at least:
1. raw duplicate object storage;
2. fixed-size chunk deduplication;
3. content-defined chunking at several minimum/average/maximum sizes;
4. schema-aware chunk boundaries for canonical records, receipts, and state deltas;
5. structural deduplication followed by standard compression.

For each corpus and class, report:
- original bytes;
- unique chunk bytes;
- manifest bytes;
- number of chunks and duplicate references;
- reconstruction throughput and random-range read amplification;
- CPU, allocations, and peak memory;
- insertion-shift sensitivity;
- corruption/missing-chunk detection behavior.

The current synthetic corpus is insufficient to select a chunking strategy. Captured, reproducible public-chain data is a prerequisite for production conclusions.

## Next design gates

1. Define a canonical manifest schema with explicit version and algorithm identifiers.
2. Prototype content-defined chunking and compare against this fixed baseline.
3. Add range reconstruction without weakening full-object verification.
4. Define reference roots and atomic publication before implementing persistence or GC.
5. Evaluate authenticated manifest commitments and availability separately.
