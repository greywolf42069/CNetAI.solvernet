# Structural Deduplication Prototype: Content-Defined Chunking

**Status:** Experimental SDK benchmark primitive; not a protocol format or production store.
**Date:** 2026-12-06

## What is implemented

`sdk/go/storagebench/cdc.go` adds a deterministic gear-hash content-defined chunker with a 64-byte rolling window beside the fixed-size baseline:
- explicit algorithm identifier `GearWindowV1` (2);
- caller-configured minimum, power-of-two average target, and maximum chunk sizes (the final tail may be smaller than the minimum);
- deterministic boundary selection using a 64-byte sliding fingerprint that persists across chunk boundaries;
- SHA-256 content IDs remain the integrity mechanism; the gear hash only selects boundaries;
- variable-length manifests record both ordered chunk IDs and exact chunk lengths;
- reconstruction checks algorithm identity, configuration, lengths, content IDs, total length, and caller output limit;
- per-corpus-class benchmarks measure duplicate-object chunking and deduplication.

The manifest has a strict, bounded benchmark encoding (`SLCD`, encoding version 1) with caller-supplied object and chunk limits. This is an experimental encoding, not the canonical protocol PayloadManifest schema. No persistence, authenticated root, or availability protocol is defined.

## Why compare fixed and content-defined chunking

Fixed chunks have simple boundaries but a front insertion shifts all subsequent boundaries. Content-defined chunking attempts to resynchronize at content-derived boundaries, increasing reuse when objects share shifted regions. This is a hypothesis to measure, not a guaranteed saving: chunking overhead, CPU, metadata, and corpus structure can erase the benefit.

## Boundary algorithm

The prototype uses a deterministic 64-bit gear mixing function over each byte and a 64-byte buzhash-style sliding window. The rolling fingerprint advances for each incoming byte using a 64-byte circular window:

`h = ROTL(h, 1) XOR gear(incoming) XOR ROTL(gear(outgoing), 64)`

The outgoing term is omitted until the window is full. After the minimum size, a boundary is selected when the low bits match the average-size mask. The maximum size is a hard stop; only the final object tail may be shorter than the configured minimum. The fingerprint persists across chunk boundaries. After a prefix insertion, the outgoing bytes eventually leave the window, allowing fingerprints and later boundaries to resynchronize. The average target must be a power of two to make the mask unambiguous.

This is a deliberately small, auditable baseline, not a claim of equivalence to a standardized FastCDC implementation. A future boundary-function or window change must receive a new manifest algorithm ID. The current in-memory ID is `GearWindowV1` (2).

## Correctness and security boundaries

- Chunk IDs authenticate bytes only under the collision-resistance assumption of SHA-256.
- Boundary selection is not cryptographic authentication.
- The manifest must preserve order and exact lengths.
- Decoder/wire-format limits remain unimplemented; the in-memory reconstruction API enforces an output limit.
- No authenticated manifest root, signature, consensus acceptance, availability, repair, or garbage collection is implemented.
- Chunk boundaries and lengths can reveal content structure; this prototype makes no confidentiality claim.

## Required experiment

Run fixed and content-defined benchmarks against every deterministic synthetic corpus class, then repeat with reproducible public-chain captures. Compare:
- unique chunk bytes and duplicate bytes eliminated;
- manifest bytes and chunk-reference count;
- CPU, allocations, throughput, and peak memory;
- insertion/deletion shift sensitivity;
- random-range reconstruction amplification;
- missing/corrupt chunk detection.

The exact-duplicate benchmark is a controlled upper-bound reuse case, not a realistic workload distribution. `BenchmarkInsertionShiftReuse` adds a one-byte prefix insertion and reports fixed-vs-CDC duplicate bytes, manifest overhead, and chunk-reference counts for every corpus class. These are benchmark outputs, not production conclusions; near-duplicate fixtures and captured chain data remain necessary.

## Next gates

1. Measure shifted-overlap resynchronization against fixed chunks over each corpus class.
2. Benchmark multiple min/average/max profiles rather than selecting one from synthetic data.
3. Review the bounded benchmark encoding and define the canonical protocol manifest schema separately.
4. Specify authenticated manifest commitments, reference roots, atomic publication, and crash-safe GC before persistence.
5. Compare CDC against schema-aware segmentation and structural/state-subtree reuse.
