# Shared immutable chunk-pack archive V2 proposal

**Status:** Architecture proposal only. V1 remains unchanged. No V2 format or cutover is authorized by this document.

## Why V2

The V1 writer materializes a complete new payload and index generation for every distinct snapshot. The first deterministic baseline measured 1,564×–39,512× file-byte write amplification for synthetic changes of 16–173 bytes. It also found substantial byte-identical payload overlap between adjacent generations. The next experiment should exploit that overlap without weakening V1's atomic publication or leased-reader guarantees.

## Proposed layout

~~~text
archive-v2/
  ARCHIVE_HEAD_V2
  generations/<generation-id>/
    root.bin
    page-XXXXXXXXXX.bin
    pack-refs.bin
  packs/<pack-id>.dat
  leases/<generation-id>.lock
~~~

Each pack is immutable and content-addressed. A pack contains a sorted sequence of newly introduced chunks plus a deterministic offset table or a small pack-local index. The generation index maps each logical chunk ID to (pack ID, offset, stored length, plain length). A generation references both newly created packs and packs inherited from its predecessor.

V2 uses separate magic/version and directory names. It does not reinterpret V1 HEAD, root/page encodings, or chunks.dat. This permits independent testing and rollback.

## First prototype scope: predecessor reuse

The first implementation should look up reusable chunks only in the current HEAD generation. It does not need a global object catalog and does not search all historical generations. For sequential state snapshots, the immediately previous snapshot is the most important reuse set; broader historical reuse can be evaluated after the format and GC invariants are proven.

Write sequence under the exclusive publication lock:

1. Resolve and validate the current HEAD generation.
2. Deduplicate the new snapshot by chunk ID.
3. Reuse existing pack locations for IDs present in the current generation and byte-verify any candidate before trusting the reference.
4. Write only newly introduced chunks into a staged immutable pack; sync the file and pack directory, then rename to its content-derived pack ID.
5. Build a generation-local index whose entries include pack ID and positional location. Encode and validate the complete root/page tree.
6. Write pack references and generation commitment; sync the staged generation directory and atomically publish the immutable generation.
7. Write and sync a temporary V2 HEAD, atomically rename it, and sync the archive root.
8. A crash before HEAD publication may leave an unreferenced pack or generation. It must never make an incomplete generation visible; GC may reclaim unreferenced artifacts after validating reachability.

## Reader and integrity invariants

- Reader resolves HEAD and acquires the generation lease while holding the shared publication lock, exactly as V1 does.
- Reader opens every referenced pack descriptor before releasing the publication lock; it holds those descriptors and the generation lease for the handle lifetime.
- Positional reads verify chunk ID and declared plain/stored lengths. A bad pack location or mismatched content ID fails closed.
- Metadata-only open validates HEAD, generation commitment, index pages, pack references, and pack file sizes without hashing every pack byte.
- Full audit hashes every referenced pack and validates every referenced chunk record. Unreferenced pack bytes are not part of a generation's integrity claim.
- A generation's commitment binds its root, all page IDs/page bytes, sorted pack references, and pack identities. Pack identity is a domain-separated digest over canonical chunk IDs, lengths, and bytes.

## GC invariants

GC holds the exclusive publication lock, so no reader can be between HEAD resolution and lease acquisition.

1. Determine retained generations: current HEAD, requested retention set, and any generation whose exclusive lease cannot be acquired non-blockingly.
2. Delete only unleased generations outside that set.
3. Recompute the live pack set from every retained generation, including leased generations skipped in step 2.
4. Delete a pack only if it is absent from the complete live pack set.
5. Sync generation, pack, lease, and archive directories after removals.

Pack deletion must not be based only on the current HEAD: old retained snapshots and long-lived readers may still reference packs that the current generation no longer needs.

## Index and pack format questions to settle experimentally

- An 80-byte leaf entry (chunk ID 32 + pack ID 32 + offset 8 + stored length 4 + plain length 4) reduces 4 KiB leaf capacity from 84 to 50 records. Measure tree depth, index bytes, lookup cost, and metadata reuse before freezing this encoding.
- Decide whether pack offset tables are embedded in generation index pages or stored in pack-local sidecars. Prefer one canonical source of location truth.
- Bound pack size and decide whether one new pack per generation is sufficient. Small packs reduce rewrite cost but increase open descriptors and GC metadata; pack aggregation reduces descriptor count but may require compaction.
- Define crash cleanup for staged packs, published-but-unreferenced packs, and generation directories. Orphans must be harmless and discoverable.
- Benchmark a single predecessor-reuse prototype against V1 using the exact same corpus digest and file-byte accounting.

## Prototype progress: pack and location-table primitives

The first isolated Go primitives now exist in `sdk/go/storagebench/archive_pack_v2.go`:

- `BuildArchivePackV2` deduplicates the incoming chunk set, reuses predecessor candidates only after checking the candidate bytes against the content ID and the incoming bytes, and writes only genuinely new unique chunks into a deterministic sorted pack buffer.
- `ArchivePackLocation` is an 80-byte logical record: chunk ID (32), pack ID (32), pack offset (8), stored length (4), plain length (4).
- `EncodeArchivePackV2Locations` / `DecodeArchivePackV2Locations` provide a versioned, canonical, checksummed `SLPR` location table with strict ordering, framing, length, and integer-overflow checks.
- `VerifyArchivePackV2` verifies that all records referencing a given pack cover its bytes contiguously in canonical chunk-ID order, each chunk hashes to its ID, and the domain-separated pack digest matches the pack ID.
- `WriteArchivePackV2File` publishes a verified pack through a synced staging file, content-derived filename, atomic rename, and directory sync under the archive writer lock. Existing identical pack files are idempotent; mismatched content is rejected.
- Each pack now has a durable `.refs` sidecar containing its **complete immutable pack-local inventory**. Generation reference tables may contain only a subset of that inventory; readers verify the full pack against the sidecar and then confirm every generation-local reference matches the corresponding sidecar record. This avoids incorrectly requiring later generations to retain chunks they no longer reference.
- `ReadArchivePackV2File` rejects non-regular files and verifies pack contents against the pack-local sidecar before returning bytes. It then checks the generation's subset references. Its caller must already hold the generation lease; this helper does not acquire or infer reachability.

The pack builder, location-table codec, and verifier are pure in-memory primitives; the pack file helper now handles one durable immutable pack file. This still does **not** publish a generation HEAD, manage generation leases, or run pack GC. The filesystem writer/reader/GC implementation remains the next phase. Predecessor candidate data must be obtained from a leased, already-verified prior generation by the future caller; the builder itself has no filesystem access.

The first tests cover deterministic predecessor reuse, byte verification, new-pack-only payload, durable file publication and idempotent re-publication, pack-local inventory sidecars, subset references across generations, verified reads and tamper rejection, canonical location-table round trips, checksum corruption, location-count limits, offset overflow, non-canonical ordering, trailing bytes, deterministic output independent of input order, empty-chunk rejection, and pack payload corruption. Linux and macOS CI should run these tests before any filesystem work is layered on top.

## Prototype progress: isolated generation and HEAD publication

A second prototype layer now exists in `sdk/go/storagebench/archive_generation_v2.go`:

- `SLGM` manifests bind the previous generation ID, the SHA-256 of the exact canonical pack-reference table, and its byte length. The generation ID is domain-separated and derived from those values.
- `SLHD` is a separate fixed-width V2 HEAD with its own checksum and manifest commitment. V1 `ARCHIVE_HEAD` is untouched.
- `PublishArchivePackV2Generation` durably writes a new pack first, then serializes generation publication under the existing archive writer lock. It stages and syncs `pack-refs.bin` and `manifest.bin`, syncs and renames the immutable generation directory, then writes/syncs/renames `ARCHIVE_HEAD_V2` and syncs the archive root.
- The writer requires an explicit expected-parent generation. If HEAD changed since the caller prepared its predecessor reuse map, publication fails with `ErrArchiveGenerationV2Conflict`; an already-written pack can remain as a harmless orphan.
- Every inherited chunk location must exactly match the immediate predecessor's location table. All referenced packs are opened without following symlinks and fully verified before HEAD publication.
- `LoadArchiveGenerationV2Snapshot` validates V2 HEAD, manifest checksum/commitment, reference-table hash/length, and canonical location encoding. It does not open packs or claim reader lease safety.
- `OpenArchivePackV2Snapshot` resolves HEAD under the shared publication lock, acquires a V2-prefixed generation lease, opens every referenced pack descriptor, validates pack-local sidecars and file bounds without hashing payload bytes, then releases the publication lock. `ReadChunks` uses positional reads and content-ID verification; `FullAudit` hashes each complete pack against its full sidecar inventory. `Close` releases descriptors and the lease. `PredecessorCandidates` reads only incoming chunk IDs already present in the leased generation and returns byte-verified locations/data for the builder, leaving new IDs to be packed.
- `PruneArchivePackV2Generations` holds the exclusive publication lock, retains the newest requested generations plus current and leased generations, validates all retained reference tables and pack-local inventories, then removes only packs absent from the complete retained-generation live set. Pack files and their `.refs` sidecars are collected together. A held V2 snapshot lease preserves both its generation and every pack it references. Retention follows the committed `Previous` chain rather than filesystem modification times.
- Publication fault hooks cover generation sync, generation rename, temporary HEAD sync, and post-HEAD publication. A retry can validate and reuse an identical generation directory left by a crash after generation rename but before HEAD publication, then complete the HEAD commit.

This is intentionally an intermediate persistence milestone, not yet a complete archive reader. The reference table is currently a flat canonical table rather than the proposed paged 80-byte index tree. V2 now has a leased snapshot handle and selected-read/full-audit split. Pack-aware GC now has an initial lease-aware implementation and tests for old-reader retention, collection after lease release, and shared inherited-pack preservation. It still needs broader crash/fault-injection coverage and adversarial review before the V2 storage lifecycle can be considered complete. Initial deterministic fault-injection tests now cover a stop after generation rename (old HEAD remains visible, retry completes publication) and a stop after HEAD publication (new generation remains readable). The full crash matrix is still outstanding. The V2 directory and HEAD namespace are isolated from V1. Linux and macOS CI now include the generation codec/publication tests.

## V2 write-amplification measurement harness

`archive_v2_economics_test.go` now replays the same four mutation fixtures and six chunking strategies used by the V1 archive economics harness. For each pair it creates a V2 predecessor generation, opens a leased snapshot, extracts verified predecessor candidates for incoming IDs, builds/publishes the next generation, and accounts for the new pack payload, pack-local sidecar, generation reference table, manifest, and V2 HEAD bytes. It also runs the V1 measurement helper over the identical fixture/strategy and reports both file-byte totals, write amplification, and percentage reduction.

The accounting assertion requires new pack payload bytes to equal current unique payload bytes minus byte-identical predecessor-reusable payload bytes. This is still filesystem file-byte accounting, not physical device write amplification. It is a deterministic synthetic comparison; the benchmark smoke is not a production latency claim. The workflow now includes the V2 accounting test and one-iteration benchmark smoke alongside the V1 baseline.

### First measured V1 versus V2 result

Linux CI run `47931386784`, commit `2c60861`, Go 1.25, one-iteration benchmark smoke. All 24 fixture/strategy pairs passed accounting. The same helper measured V1 and V2 on the exact same synthetic mutation pair.

| Mutation fixture | V1 file-byte write amp | V2 file-byte write amp | V2 file-byte reduction |
|---|---:|---:|---:|
| shifted regions | 1,564–2,417× | 33.32–1,633× | 31.73–97.87% |
| partial record updates | 9,338–9,433× | 3,897–9,241× | 1.04–58.68% |
| repeated state subtrees | 17,928–33,288× | 1,404–5,575× | 83.25–92.91% |
| object-size distribution | 38,898–39,512× | 2,861–16,647× | 57.20–92.76% |

Across all 24 pairs, V2 reduced accounted final-file bytes by **1.04%–97.87%**. The weakest case is partial-record updates with fixed 16 KiB chunking: reuse found zero common payload bytes, so V2's generation/pack metadata overhead produced only a 1.04% reduction. The strongest is shifted regions with schema-aware 4 KiB chunking: 97.87% reduction (V1 270,645 B versus V2 5,765 B). These numbers show the chunking/reuse policy is a first-order economic lever; V2 does not guarantee large savings when the chosen segmentation fails to preserve chunk identity. Within this particular corpus, schema-aware 4 KiB segmentation produced the lowest V2 write bytes for all four fixture families (5,765 B shifted; 167,592 B partial updates; 22,456 B repeated subtrees; 57,224 B object-size distribution). That is evidence for testing schema-aware boundaries, not proof they will win on arbitrary chain data: the fixtures supply explicit segment boundaries that real workloads must independently justify.

V2 accounting includes new pack payload bytes, the full pack-local inventory sidecar, generation reference table, manifest, and V2 HEAD. V1 accounting includes the complete new V1 generation files plus V1 HEAD. This remains final-file byte accounting, not filesystem journal traffic or physical SSD/NAND writes. The benchmark is one iteration per pair and is not a stable latency measurement; the mutation corpus is synthetic and not a claim about production chain workloads. Linux unit/race/vet and all benchmark smoke steps passed; the macOS archive job was still queued at the time this result was recorded.


## Acceptance gates

- V1 tests remain unchanged and green.
- V2 writer/reader/GC are isolated and never share HEAD names or on-disk magic with V1.
- Fault injection at every pack, generation, and HEAD publication boundary leaves either the previous valid HEAD or the new fully valid HEAD.
- Readers pinned to an old generation can complete reads while a new generation publishes and GC runs.
- GC never deletes a pack reachable from any retained or leased generation.
- Corrupt pack bytes, pack references, offsets, and chunk IDs fail closed.
- Benchmark proves the expected payload write reduction while reporting index/pack-reference overhead, pack count, open descriptor count, and GC cost.
- No default switch or migration until the V2 prototype has Linux/macOS race and crash coverage and measured storage economics.

## Explicit non-goals for the first prototype

- Global historical chunk lookup beyond the predecessor generation.
- In-place pack mutation or compaction.
- Compression or codec negotiation.
- Network protocol or consensus commitment changes.
- Automatic V1 migration or default-path cutover.