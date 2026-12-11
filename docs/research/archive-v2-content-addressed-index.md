# V2 content-addressed index: format and experiment plan

**Status:** V2 manifest v3 implementation in progress. New v3 generations commit the V2I root and dictionary in the existing `ARCHIVE_HEAD_V2` lineage; legacy v2 generations remain readable. The pre-v3 separate V2I HEAD path is retained only for legacy compatibility. No migration, default switch, merge, or cutover is authorized.

## 1. Problem statement

The current V2 generation stores a canonical flat `SLPR` location table. Each record is 80 bytes:

- chunk ID: 32 bytes
- pack ID: 32 bytes
- pack offset: 8 bytes
- stored length: 4 bytes
- plain length: 4 bytes

The table is rewritten for every generation. Payload reuse therefore does not imply metadata reuse. The existing `index.go` / `index_page.go` implementation is useful prior art, but it is not a durable content-addressed index: it allocates numeric page IDs, retains an in-memory page map, and its leaf records omit pack IDs because offsets address one logical byte stream.

The next experiment must isolate metadata persistence from payload reuse and compare against the flat V2 table using identical logical snapshots.

## 2. Proposed immutable page format (experiment V2I)

Use a separate namespace and magic/version. Do not reinterpret `SLIX`, `SLPR`, V1 index pages, or existing V2 generation files.

A page is exactly 4096 bytes. The content address is:

```
page_id = SHA256("SOLVERNET/ARCHIVE-INDEX-PAGE/V2I\\0" || page_bytes)
```

The page bytes contain no page ID. This avoids a self-referential hash and permits byte-identical pages to be shared across generations. The final 32 bytes hold a domain-separated page checksum; zero padding is mandatory.

Suggested 16-byte header:
- magic: 4 bytes (`SLIP`)
- format version: 1 byte
- level: 1 byte (0 = leaf)
- flags/reserved: 2 bytes, zero
- record count: 4 bytes
- reserved: 4 bytes, zero

### Leaf record: 52 bytes

- chunk ID: 32 bytes
- pack-dictionary index: 4 bytes
- pack offset: 8 bytes
- stored length: 4 bytes
- plain length: 4 bytes

With 16-byte header and 32-byte checksum, usable payload is 4048 bytes: 77 leaf records (4048 / 52 = 77, with 44 bytes of padding).

### Internal record: 64 bytes

- first chunk ID in child subtree: 32 bytes
- child page content ID: 32 bytes

Capacity is 63 internal records (4032 bytes), with 16 bytes remaining padding.

The root is itself an immutable page and is referenced by its content ID from the generation manifest. Empty-index representation must be explicit and canonical (for example, a distinguished zero root ID plus zero entry count); do not invent an all-zero page hash.

## 3. Pack dictionary and stable-index rule

A 52-byte leaf is only useful if dictionary indices remain stable enough for unchanged pages to retain their hashes.

Proposed generation dictionary:
- ordered list of 32-byte pack IDs;
- generation starts from its predecessor's dictionary, preserving every existing index;
- newly introduced pack IDs are appended in deterministic sorted order;
- indices are never reassigned or reused within a lineage;
- leaf entries may reference only an in-range dictionary index;
- the generation separately commits the dictionary bytes and root page ID.

A dictionary entry alone does **not** make a pack live. GC must derive pack reachability from pack indices actually referenced by reachable leaf entries, across every retained or leased generation.

Trade-off: append-only dictionaries can accumulate dead pack IDs. Measure this explicitly. A later, separately versioned compaction epoch may rebuild the dictionary and rewrite all pages; do not silently compact or remap during ordinary publication. The experiment should report dictionary bytes and dead-entry fraction per generation.

Alternative to evaluate: pack IDs directly in leaves (80-byte records). It avoids dictionary lineage semantics but has lower leaf fanout and likely worse page reuse. Include it as a control, not as an assumed loser.

## 4. Tree construction and reuse

- Sort leaf records by raw chunk ID bytes; reject duplicates.
- Pack records into canonical leaf pages.
- Build internal levels from child first-ID + child content ID, preserving strict fence ordering.
- Hash every encoded page and publish it under its content ID.
- A page already present is reusable only after its exact bytes match the expected encoding; a hash-name collision with different bytes is fatal.
- Generation manifest commits root page ID, dictionary hash/length, entry count, predecessor generation, and format version.
- New generation page set is the transitive closure of pages reachable from its root. Unreachable staged pages are harmless orphans and GC candidates.
- For the first prototype, rebuilding the full logical tree and deduplicating identical page bytes is acceptable. Then add path-copying only if the measurements justify the added complexity. This separates content-address reuse correctness from incremental tree mutation correctness.

Important: appending a pack ID to the dictionary must not change existing dictionary indices. Adding a chunk changes only its target leaf and ancestors in a path-copying implementation; a full rebuild may still reproduce identical unaffected page bytes because their records and dictionary indices remain unchanged.

## 5. Reader, integrity, and GC invariants

Reader:
1. Resolve HEAD and acquire the generation lease under the shared publication lock.
2. Validate manifest commitment and dictionary checksum/encoding.
3. Read the root and descend by sorted fences; validate each page's content hash, checksum, level, ordering, and zero padding before use.
4. Validate leaf dictionary indices and offset arithmetic before opening/reading the referenced pack.
5. Keep opened pack descriptors and the generation lease for the snapshot lifetime.
6. Selected chunk reads verify content ID; full audit traverses every reachable page, validates every leaf reference, and audits complete referenced pack inventories.

GC:
- Hold the exclusive publication lock.
- Retain current, configured ancestors, and every generation whose lease cannot be acquired non-blockingly.
- Mark index pages from each retained generation's root; delete only unmarked page files.
- Derive live packs from leaf references reached during those traversals—not from dictionary membership alone.
- Validate all retained roots/pages/dictionaries and pack metadata before deleting any page or pack. Fail closed on corruption.
- Sync affected directories after removals.
- A reader must acquire its lease before releasing the shared publication lock, preserving the existing HEAD-to-lease race protection.

## 6. Required adversarial tests

Encoding:
- empty tree, one record, exact page-capacity boundaries, capacity + 1, multi-level tree;
- noncanonical order, duplicate chunk IDs, duplicate/invalid fences, invalid levels;
- bad checksum, bad content hash, nonzero reserved bytes/padding, truncated/oversized pages;
- zero/out-of-range dictionary indices, offset + length overflow, zero lengths;
- malformed dictionary count/length, duplicate pack IDs, invalid append-only predecessor relation.

Persistence and crash behavior:
- byte-identical page dedup across generations;
- same page ID with different bytes rejected;
- crash after page temp sync, after page rename, after generation directory sync, and before/after HEAD rename;
- orphan pages collected without touching pages reachable from retained or leased roots;
- stale-parent writer rejected.

Reader/GC concurrency:
- snapshot remains readable across publication and GC;
- old leased generation pins its pages and packs;
- after lease close, unreachable pages and packs become collectible;
- corrupted retained page causes GC to fail closed before deleting any pack;
- dictionary entries unused by all reachable leaves do not pin packs.

## 7. Measurement protocol

Use the existing four mutation fixtures and six chunking strategies, with the exact same corpus digest as the V1/V2 economics runs. Compare at least:
1. V1 full-generation file-byte accounting;
2. current V2 flat 80-byte location table;
3. V2I 52-byte dictionary-index leaves;
4. V2I 80-byte direct-pack-ID leaves as a control.

Report per fixture/strategy:
- payload bytes newly written;
- pack sidecar bytes;
- dictionary bytes;
- index-page bytes newly created versus reused;
- manifest/HEAD/generation metadata bytes;
- total final-file bytes and reduction against both baselines;
- page count, tree depth, average leaf occupancy, dead dictionary entries;
- cold open pages/bytes read, point lookup pages/bytes, range traversal pages/bytes;
- full-audit bytes and duration separately from metadata-only open.

Do not label final-file byte accounting as physical NAND write amplification. Benchmark stable repeated runs and report distributions; a one-iteration smoke test is only a correctness gate. Keep synthetic fixture results explicitly scoped to those fixtures.

## 8. Implementation sequence

1. Add pure codecs and property/fuzz tests for V2I page and dictionary formats. No filesystem integration.
2. Add deterministic full-tree builder and verifier; test page identity/reuse across adjacent synthetic generations.
3. Add filesystem page store with immutable content-addressed writes, sync/rename, collision checks, and orphan handling.
4. Add a separate V2I generation manifest/HEAD path and leased reader; leave current V2 untouched.
5. Add reachability GC for pages and packs, including active leases and fail-closed validation.
6. Add economics and reader-cost benchmarks against flat V2.
7. Only after independent review and CI evidence, decide whether path-copying is worth implementing. No default switch or migration is implied.

## 9. Open questions

- Is a single pack dictionary per generation small enough, or should it be a separately content-addressed immutable object with lineage references?
- Should page checksums use SHA-256 only (content ID doubles as integrity check), or retain a shorter in-page checksum for early corruption detection? Avoid redundant hashing unless it improves measured read behavior.
- What is the target maximum pack count per generation and dictionary size before a compaction epoch is required?
- Should range scans use sibling links? Sibling links simplify iteration but make leaf page identity depend on neighbors and can increase rewrite fanout. Prototype parent-stack traversal first; add sibling links only with evidence.
- How much page reuse does full rebuild plus content-address dedup achieve before path-copying? Measure this before implementing mutable-tree algorithms.


## 10. Prototype status (2026-12-09)

Implemented in `sdk/go/storagebench`:

- `archive_index_v2i.go`: canonical 4 KiB page and append-only pack-dictionary codecs. Pages use 52-byte leaf records and 64-byte child fences, domain-separated page identity/checksum, strict reserved-byte and zero-padding checks, sorted records, and checked offset arithmetic. Dictionary encoding rejects zero and duplicate pack IDs, including non-adjacent duplicates.
- `archive_index_v2i_tree.go`: deterministic bottom-up full-tree construction, content-addressed page map, depth/page counts, byte-identical page reuse accounting, and full-tree validation for page hashes, levels, fences, ordering, dictionary bounds, and reachability.
- `archive_index_v2i_disk_validate.go`: streaming full-tree validation from disk. It verifies every reachable page, level, fence, leaf ordering, dictionary bound, cycle/shared-page rejection, page count, entry count, and depth while retaining only page IDs for GC reachability.
- `archive_index_v2i_lookup.go`: generic page-reader point lookup with content-address verification, descending-level checks, and selected-path fence checks.
- `archive_index_v2i_range.go`: inclusive bounded range traversal. It descends through lower-bound fences and reads only intersecting leaf pages; `ReadRange` resolves the corresponding payload chunks.
- `archive_index_v2i_records.go`: conversion from V2 pack locations into compact leaves while preserving the predecessor dictionary prefix and appending new pack IDs deterministically.
- `archive_index_v2i_generation.go`: canonical fixed-width `SLIM` generation manifest and `SLIH` HEAD codecs. The manifest binds the V2 archive generation, predecessor V2I generation, root page ID, dictionary hash/size, entry/page counts, and tree depth; generation IDs are content-derived.
- `archive_index_v2i_store.go` and `archive_index_v2i_persist.go`: durable content-addressed page and dictionary objects, immutable generation manifests, and atomic V2I HEAD publication. Publication holds the archive lock across staging and HEAD replacement so GC cannot delete not-yet-reachable objects. Crash-before-HEAD artifacts are reusable on retry; post-HEAD retries verify the committed objects.
- `archive_index_v2i_snapshot.go`: leased snapshots pin both the V2 payload generation and V2I metadata generation. Open streams full-tree validation instead of retaining every encoded page. Point and range reads use a 128-page LRU cache. Open cross-checks the sorted V2I leaves against the sorted V2 references table.
- `archive_index_v2i_gc.go`: page/dictionary/generation reachability GC. It retains the current ancestry depth and active leases, validates every retained tree/dictionary/payload reference before deletion, and preserves pages shared by retained roots.
- `archive_pack_v2_snapshot.go`: V2 read snapshots use compact sorted reference entries and validate referenced offsets/lengths against pack bounds in one linear pass. They do not scan the pack-local GC sidecar on every open. Selected reads verify the requested chunk content ID; `FullAudit` and pack-aware GC validate the complete sidecar inventory.
- `archive_generation_v2_gc.go`: V2 pack GC treats every extant V2I generation as a reference to its associated V2 archive generation. Run V2I GC before V2 pack GC to remove old V2I roots and then reclaim their now-unreferenced payload packs.
- `archive_generation_v2i.go`: `PublishArchivePackV2WithIndex` is the combined, retryable publication path. It validates both expected parents before advancing V2, publishes V2 first and V2I second, and recovers idempotently after interruption at either HEAD boundary.
- Tests cover codec round trips/corruption, decoder fuzz seeds, multi-level trees, deterministic roots, cross-generation page reuse, page-store idempotence and symlink defense, generation/head checksums, V2I publication crash boundaries, combined V2/V2I publication recovery, snapshot reads, point/range reads, bounded cache size, active leases, shared-page retention, corrupt-root/head fail-closed behavior, GC coordination, and sidecar/read-path separation.

V2I remains experimental. V1 and current V2 defaults are unchanged. No migration, default switch, merge, or cutover is authorized.

## 11. Verification, measured economics, and remaining boundary

### Verified CI

- Runs #605/#606 passed the corrected V2I codec/tree baseline.
- Runs #613/#614 passed page-store tests; #625/#626 passed generation-manifest/HEAD codecs; #628/#629 passed V2I publication.
- Runs #649/#650 and #652 passed V2I GC and the complete Linux gate.
- Runs #654/#655 passed after restoring the workflow to exactly one Linux job and one macOS job; macOS selection includes V2I tests.
- Runs #656/#657 and #658/#659 passed V2/V2I GC coordination and integration tests.
- Runs #661/#662 through #681/#682 passed V2 pack staging serialization, V2/V2I parent checks, crash hooks, post-HEAD retry behavior, combined publication, and corrupt-HEAD/root fail-closed tests.
- Runs #689/#690 passed the expanded V2I snapshot benchmark gate.
- Runs #713/#714 passed streaming tree validation; #721/#722 passed streamed GC reachability; #723/#724 passed compact V2 snapshot lookup integration.
- Runs #739/#740 passed metadata accounting and the compact-reference/snapshot benchmark baseline.
- Runs #743/#746 passed multi-level V2I range tests.
- Runs #747/#750 passed the separation of payload reads from GC sidecar validation.
- Runs #751/#752 passed the V2 read-path sidecar deferral and linear location validation.
- Runs #753/#754 passed the V2 reference checksum allocation change.
- Runs #755/#756 passed the bounded-cache test; runs #757/#758 passed the streamed merge-validation follow-up.
- Runs #773/#774 passed fixed-buffer raw-page validation on Linux and macOS; #775/#776 passed the retained-heap benchmark additions.
- Runs #779/#780 and #782/#783 passed the corrected candidate-versus-additive accounting output and retained-heap measurements.

Two workflow-edit regressions occurred during targeted text replacement of the long YAML file. The workflow was restored from a canonical complete definition and checked to contain one Linux job and one macOS job. The current workflow includes V2I metadata accounting output and the V2I snapshot/range benchmarks. Do not treat the malformed-workflow runs as Go test failures.

### V3 authoritative metadata accounting and one-iteration benchmark smoke

The CI accounting test uses 10,000 entries and eight pack IDs. This now compares complete generation metadata under the two actual formats, including each format's manifest and the shared V2 HEAD:

| Component | Legacy flat V2 | V2 manifest v3 |
|---|---:|---:|
| Location index | 800,048 B flat refs | 415,909 B compressed pages |
| Pack dictionary | — | 304 B |
| Generation manifest | 112 B | 160 B |
| Shared `ARCHIVE_HEAD_V2` | 104 B | 104 B |
| **Total** | **800,264 B** | **416,477 B** |

The fixture now uses SHA-256-distributed chunk IDs rather than sequential, highly compressible IDs. For this 10k/eight-pack fixture, v3 is **47.96% smaller** than legacy flat generation metadata, saving 383,787 serialized bytes. New generations omit generation-level `pack-refs.bin`. Sparse 4 KiB pages are stored with deterministic gzip only when compression saves at least 512 bytes; near-full/random pages stay raw. The reader accepts both compressed and legacy raw page files. Payload packs and pack-local `.dat.refs` sidecars are common to both layouts and excluded, as are filesystem block rounding and device-level write amplification.

The latest green Linux smoke on the V3 streaming snapshot path (run #928, one iteration per benchmark) measured:

- V2I snapshot open, 10k entries: 7.52 ms / 1.33 MB allocated
- V2 pack snapshot open, 10k entries: 7.46 ms / 1.34 MB allocated
- V2I point lookup: 104.5 µs / 31.7 KB allocated
- V2I read of 32 chunks: 1.49 ms / 434 KB allocated
- V2I range of 32 keys: 172 µs / 49.5 KB allocated
- V2I tree build: 5.03 ms for 10k entries; 52.47 ms for 100k entries
- V2I snapshot open, 100k entries: 69.91 ms / 12.11 MB allocated
- V2 pack snapshot open baseline, 100k entries: 69.05 ms / 12.24 MB allocated
- Post-GC retained heap at 100k: 46,088 B for V2I snapshot versus 90,312 B for V2-only snapshot

The streaming V3 reader does not materialize a per-chunk location array when opening a snapshot. It validates the complete tree from fixed-size pages, retains only the dictionary and distinct referenced pack IDs, and performs point reads through a bounded 128-page cache. `ArchiveIndexV2ISnapshot.ReadChunks` delegates to the already-validated V2 snapshot so each requested V3 chunk traverses the tree only once. Compared with the earlier additive prototype's 100k open at 57.25 MB allocated and roughly 8.0 MB retained, this V3 run reduced one-iteration allocation by about **78.7%** and retained heap by more than 99%. These are one-iteration smoke measurements, not stable latency distributions or RSS; repeated/cold-cache distributions remain outstanding.

### Cross-generation write economics and page reuse

Run #951 exercised 24 mutation-corpus/strategy pairs with actual V3 publication and compared exact newly-created file bytes against the legacy V2 writer. V3 wrote fewer bytes in **24/24** cases; the observed reduction ranged from **0.19% to 43.10%**. This accounting includes new pack payloads and sidecars, new compressed index pages, new dictionary bytes, the 160-byte v3 manifest, and the 104-byte shared HEAD. It excludes directory metadata and physical-device write amplification. These are one-iteration smoke results, not repeated workload distributions.

The first replay showed **zero reused pages in all 24 cases**. The diagnostic replay in #967 established that this is not because every location changed: the cases contain 24–301 entries, with 0–281 unchanged locations; 23/24 cases have at least one unchanged location, but each generation has only 1–5 pages, and at least one changed record lands in every page. The replay is therefore too small/coarse to expose page reuse reliably.

A 10,000-entry end-to-end publisher regression test adds 32 chunks (0.32%) distributed across all 16 key buckets and verifies that the persistent page store reuses pages rather than rewriting the entire index. It passed Linux and macOS in run #967. The 100k-entry synthetic in-memory append benchmark remains a separate result: 1,334 base pages, 1,331 reused, 3 new.

The dedicated 10k publisher benchmark (Linux run #985, before adding the experimental leaf-fill sweep to the harness) measured **141 base/current pages, 55 reused pages, 86 new pages, 249,040 B of new compressed page files, and 251,072 B total new file bytes**. The flat V2 reference table was 801,328 B; the comparable V2 total was 803,304 B, making V3 **68.75% lower** on this sparse update. The one-iteration end-to-end smoke was 365 ms and 451 MB allocated; this is a benchmark-harness allocation/timing result, not a stable latency distribution.

The same 10k workload's leaf-fill sweep (Linux run #987) found: target 8 = 613 reused / 377,885 B new pages; 16 = 302 / 298,734 B; 24 = 198 / 270,662 B; 32 = 148 / 255,173 B; 48 = 95 / 247,408 B; 77 = 55 / 249,040 B. Target 48 saved only 1,632 B of new page writes versus the default while increasing the full page-set size from 423,237 B to 440,293 B. The sweep harness allocated about 5.28 GB because it rebuilt all seven experimental trees; its 936 ms/op is not publisher latency. No tested alternative has enough net evidence to replace the 77-record default.

A five-generation extension of the same 10k workload (Linux run #992) adds 32 chunks per generation across all 16 buckets and requires positive page reuse in every generation. Across five publications it reused **295 pages**, wrote **410 new pages**, and wrote **1,197,259 B** total new V3 files versus **4,029,560 B** for the comparable flat-V2 accounting (**70.29% reduction**). Average: 59 reused and 82 new pages per generation. The one-iteration harness took 1.78 s and allocated 1.46 GB; that includes fixture construction, pack publication, and benchmark bookkeeping, and is not a production latency estimate.

A leaf-fill sweep on the 24-case corpus (Linux run #971) tested 8/12/16/24/32/48/77 records per 4 KiB leaf. Summed across all cases, 8-record leaves reused 31 pages but required 157,259 bytes of newly written compressed pages; 16-record leaves reused 12 pages and wrote 130,267 bytes; 24-record leaves reused 5 and wrote 122,078 bytes; 32-record leaves reused 4 and wrote 116,509 bytes; 48-record leaves reused 1 and wrote 112,995 bytes. The production 77-record default reused 0 but wrote only 108,502 bytes. **Smaller leaves buy some page reuse but increase page-write bytes; no tested target beats the current default on this corpus.** The default remains unchanged.

The builder still reconstructs the logical tree in memory; path-copying is not implemented.
### Publication and GC semantics

Historical pre-v3 behavior: V2 and V2I used separate HEAD files. This two-HEAD protocol is superseded for new writes by V2 manifest v3; the public `PublishArchivePackV2WithIndex` entry point now writes v3 and commits once through `ARCHIVE_HEAD_V2`.

New v3 generations carry their own predecessor link, V2I root, and dictionary commitment in the same immutable generation manifest. A legacy v2 generation can be the immediate parent of the first v3 generation; that transition rebuilds the pack dictionary from the full current location set.

For legacy two-HEAD stores, run `PruneArchiveIndexV2IGenerations` before `PruneArchivePackV2Generations`. For v3-only stores, run V2 pack GC first, then V2I object GC: the latter scans extant V2 v3 manifests and preserves their page/dictionary roots, while V2 generation GC removes obsolete v3 manifests. For mixed stores during transition, run V2I GC → V2 pack GC → V2I GC: when V3 is current, V2I GC retires the stale `ARCHIVE_INDEX_HEAD_V2I` and unleased legacy V2I generations, but preserves generations held by active legacy snapshots. The second V2I pass reclaims roots made unreachable by V2 GC. Active v3 snapshots hold the V2 generation lease, which pins both payload and index objects. The pack-local `.dat.refs` sidecar remains GC/full-audit metadata; it is not the authoritative generation location index.

### Remaining work after V3 integration

- Stable repeated latency distributions, cold-cache range throughput, 1M+ entry memory curves, and long-running fuzz campaigns.
- Path-copying; current construction rebuilds the logical tree in memory, while prefix-bucketed page grouping provides high persisted-page reuse for sparse large-index updates.
- Larger production-shaped V1/V2/V3 workload replay beyond the 24 mutation-corpus/strategy pairs already measured, including datasets with hundreds of thousands to millions of chunks.
- Explicit migration tooling and a production cutover plan. No existing store has been migrated, and no default change beyond the V3 writer API has been authorized.

The append-only dictionary intentionally preserves historical entries. Pack liveness is determined by actual leaf references reachable from retained roots, not dictionary membership. Snapshot open must continue to validate the full tree before exposing the snapshot; page reads must verify content addresses; GC must validate all retained roots before deleting any generation, page, dictionary, or pack.

## 12. V2 manifest v3: single-HEAD implementation

The user-approved format decision is now the implementation target:

- Keep the existing V2 namespace, `generations/` directory, and `ARCHIVE_HEAD_V2`.
- Continue decoding legacy `SLGM` version 2 manifests and their `pack-refs.bin` files without rewriting them.
- New publications use `SLGM` version 3. Its fixed-width manifest commits the predecessor generation, V2I root page ID, content-addressed dictionary hash/size, entry count, page count, and tree depth.
- New v3 generation directories contain `manifest.bin` only; they do **not** write generation-level `pack-refs.bin`.
- V2I pages and dictionaries remain immutable content-addressed objects in the shared page/dictionary stores. Pack-local `.dat.refs` sidecars remain for complete pack inventory validation and GC; they are not the authoritative generation location index.
- `PublishArchivePackV2Generation` now defaults to V3. `PublishArchivePackV2WithIndex` is a source-compatible wrapper around it: both legacy return slots contain the same generation identity, and the obsolete separate V2I-parent token is ignored. `PublishArchivePackV2GenerationLegacy` is an explicit compatibility/fixture writer for old flat-reference v2 generations. New commits replace only `ARCHIVE_HEAD_V2`.
- `OpenArchivePackV2Snapshot` and `LoadArchiveGenerationV2Snapshot` dispatch by manifest version. The v3 reader reconstructs sorted location entries from the committed V2I tree and dictionary. `OpenArchiveIndexV2ISnapshot` recognizes v3 and uses the V2 generation lease; it does not consult `ARCHIVE_INDEX_HEAD_V2I`.
- V2 pack GC decodes v3 manifests to discover payload reachability. V2I object GC preserves every extant v3 root, including roots pinned by V2 generation leases; once V2 generation GC removes an obsolete manifest, a subsequent V2I GC can reclaim its now-unreachable pages and dictionary.
- A v3 child may follow a legacy v2 parent. It validates exact inherited locations against that parent and initializes its append-only dictionary from the complete current location set. Subsequent v3 children preserve the prior dictionary prefix.

Implementation commits on `research/persistent-head-stagenet-sdk-0007` include the v3 codec, V3 manifest/page/dictionary loader, one-HEAD publisher, v3 snapshot dispatch, V2/V2I GC coordination, and targeted integration tests. The workflow was restored to one Linux job and one macOS job and now has an explicit v3 test gate.

**Verification status:** runs #950/#951 passed Linux and macOS with V3 page storage, the full Go suite, race tests, vet, one-million-entry tree build, 100k/1M snapshot-open and retained-heap measurements, and the 24-case write-amplification replay. Run #967 passed both platforms with unchanged-location diagnostics and the 10k-entry all-bucket sparse-publisher regression. Runs #971/#972 passed Linux on the 24-case leaf-fill sweep. Run #985 passed Linux on the dedicated 10k sparse publisher benchmark and V2 flat-reference comparison. Run #987 passed Linux on the 10k leaf-fill sweep. Run #992 passed Linux on the five-generation sparse replay. Runs #1020/#1021 passed Linux and macOS after the generic small-tree incremental-update change, including the full Go suite, race tests, vet, V3 cross-generation replay, and 10k sparse publisher benchmarks.

### Cross-generation reuse gate: measured result

The authoritative V3 publisher replay in run #1021 covers 24 fixture/strategy transitions. It observed 2,421 old location records, 2,470 new records, and **2,015 unchanged IDs with exactly unchanged pack locations** (83.2% of the old records). Despite that, the production 77-record leaf layout wrote 52 new pages and reused **zero** old pages across all 24 cases. The summed V3 file writes were 3,456,393 B versus 3,538,824 B for the legacy V2 comparison, a weighted reduction of only **2.33%**. The generic range-preserving incremental updater now handles dense small trees as well as bucketed large trees, but this replay demonstrates that its existing page fences are still too coarse for the corpus's distributed changes.

The same run proves the publisher can reuse pages on a sparse workload:

- 10k base entries plus 32 inserts across 16 key buckets: 141 base pages, 169 current pages, **106 reused / 63 new**. It wrote 113,182 B of new index pages and 117,022 B of total new files, versus 806,392 B for the legacy V2 comparison (**85.49% lower**).
- Five successive 10k sparse generations: **752 reused pages / 259 new pages**, 473,780 B of new page files and 493,780 B of total new files versus 4,058,040 B legacy V2 (**87.83% lower**).

The leaf-target sweep on the 24-case corpus exposes the trade-off rather than a free fix. At the production 77-record target it measured 108,502 B of pages and zero reuse. Target 8 measured 171,941 B (+58.5%) and 31 reused pages; target 12 measured 150,271 B (+38.5%) and 20 reused pages; target 16 measured 139,941 B (+29.0%) and 12 reused pages. Smaller pages increase metadata cost substantially while only partially restoring reuse. The sweep is diagnostic, not the production writer path.

### Remaining v3 gates

1. Find a page partition/update strategy that preserves unchanged subranges under distributed mutations without paying the 29–59% page-byte premium seen in the smaller-leaf sweep.
2. Extend the broad mutation replay to multiple successive generations and production-shaped larger indexes; the current 24-case corpus is a one-transition micro-fixture set.
3. Run repeated multi-iteration and cold-cache latency distributions; current benchmark timings are one-iteration smoke measurements.
4. Path-copying of upper internal levels remains separate: the updater preserves untouched leaves but rebuilds upper levels from their fences.

The generation writer API now defaults to V3. No existing store migration, runtime cutover, PR merge, or production deployment has occurred.

## 12. End-to-end 100k sparse publisher measurement (2026-12-11)

The existing V3 sparse-publisher CI benchmark was extended with a 100,000-entry end-to-end generation. It publishes the base archive, inserts 32 new chunks distributed across all 16 key buckets, extracts verified predecessor candidates, and publishes through the production V3 generation writer and incremental tree updater. The benchmark separately counts unchanged chunk IDs and exact unchanged pack locations, then compares the actual new files with a flat-V2 reference-table write.

Linux + macOS CI run #1026 passed on commit `499c7e90e5becf2289eb344461e6a8f1bcc25fd8`. The Linux one-iteration benchmark reported:

| Measurement | Result |
|---|---:|
| Existing entries | 100,000 |
| Insertions | 32 |
| Final entries | 100,032 |
| Existing IDs retained | 100,000 |
| Exact unchanged locations | 100,000 |
| Existing locations changed | 0 |
| Base index pages | 1,327 |
| Current index pages | 1,360 |
| Reused index pages | 1,273 |
| New index pages | 87 |
| New index-page files | 196,927 B |
| Total new files (including pack, sidecar, dictionary, manifest, and HEAD) | 200,967 B |
| Comparable flat-V2 total | 8,006,488 B |
| Reduction in new file bytes | 97.49% |
| One-iteration elapsed time | 13.997 s |
| Go allocation volume | 8,100,792,760 B |

This is an end-to-end sparse append measurement for this deterministic synthetic workload. It demonstrates exact preservation of all 100,000 existing locations and reuse of 1,273 persisted pages while publishing the new generation. It does not establish cold-cache latency, stable latency distributions, physical SSD/NAND write amplification, or production-chain economics. The allocation figure is cumulative Go allocation volume, not RSS or retained heap.

The original 24-case mutation replay remains a separate unresolved limitation: the 77-record default still yields zero reused pages in all 24 cases. The larger sparse-append result does not invalidate that adversarial result, and it does not justify changing the production leaf layout. Smaller leaf targets remain diagnostic only until a broader multi-generation workload demonstrates a net benefit without the measured page-byte premium.

## 13. Explicit unchanged-location accounting for the 24-case replay (2026-12-11)

The Linux log for PR CI run #1026 confirms that the original 24 fixture/strategy combinations are not cases with no unchanged data. Across the 24 cases, 2,015 existing chunk IDs retain exactly the same pack locations in total; 23 of 24 cases have at least one unchanged location, with per-case counts from 0 to 281. The one zero-unchanged-location case is partial-record-updates/fixed-16k.

Despite those unchanged locations, the production 77-record leaf target reuses zero pages in all 24 cases. The current micro-fixtures contain only 1–5 leaf/index pages per case, and each page is touched by at least one changed record. Thus the failure is page-partition locality under these tiny distributed mutations, not a lack of unchanged payload locations.

The same 24-case leaf-target diagnostic sweep reports:

| Leaf target | Reused pages | Total page bytes | New page bytes |
|---:|---:|---:|---:|
| 8 | 31 | 171,941 B | 157,259 B |
| 12 | 20 | 150,271 B | 139,414 B |
| 16 | 12 | 139,941 B | 130,267 B |
| 24 | 5 | 127,694 B | 122,078 B |
| 32 | 4 | 122,255 B | 116,509 B |
| 48 | 1 | 115,066 B | 112,995 B |
| 77 (current default) | 0 | 108,502 B | 108,502 B |

These are page-storage bytes for the 24-case diagnostic corpus, not full archive publication bytes. The smaller targets recover some page identity but increase total page bytes by approximately 58.5%, 38.5%, 29.0%, 17.7%, 12.7%, and 6.0%, respectively, relative to the 77-record target. The 48-record target saves only one reused page at a 6.0% total-page-byte premium. No alternate leaf target is selected.

Taken together with the 100k end-to-end result above, the evidence separates two workloads: the current layout reuses pages effectively for large sparse appends, but the small 24-case replay exposes poor reuse when all few pages are touched. The next design gate is a broader multi-generation mutation workload with enough untouched key ranges to test locality across time; a page-layout change remains deferred until that workload shows a net file-byte benefit without trading away the current large-index result.

### 12.1. Persisted page-level breakdown

A follow-up instrumentation commit, `bab480e47351c004013b109b59cc75e506f3efbe`, passed Linux and macOS CI run #1030 and classified newly published pages by decoding them through the page-store reader (so compressed and raw storage encodings are both handled). The 100k result decomposes into **64 new leaf pages and 23 new internal pages**, for 87 new pages total; 1,273 existing pages remain reused. This confirms that most new page writes are leaves, while internal-page churn is measurable but not dominant for this workload.

### 12.2. Stable internal-prefix layout experiment

The global internal-page builder groups sorted leaf-page references in consecutive groups of 63. An insertion near the beginning can therefore shift page boundaries across unrelated key ranges. A benchmark-only alternative keeps the existing leaf update algorithm, groups level-1 pages by a stable high-bit prefix of the ChunkID, and places those pages under a single root whenever the root's 63-child limit permits it. When the total level-1 fanout exceeds 63, the adaptive variant adds one level-2 page per prefix before the root. It uses the existing V2I page encoding and manifest; no production builder or on-disk format was changed.

The comparison uses the exact same 100k-entry fixture and insertion IDs for global and prefix layouts.

| 100k layout | Base pages | Base internal pages | Tree depth |
|---|---:|---:|---:|
| Global | 1,328 | 22 | 3 |
| 2-bit stable prefix | 1,331 | 25 | 3 |
| 3-bit stable prefix | 1,331 | 25 | 3 |
| 4-bit stable prefix | 1,339 | 33 | 3 |

For a single 32-record update, new page counts (leaf + internal) were:

| Mutation | Global | 2-bit | 3-bit | 4-bit |
|---|---:|---:|---:|---:|
| First prefix only | 82 | 69 | 64 | 62 |
| Last prefix only | 61 | 67 | 59 | 60 |
| Four prefixes spread | 86 | 89 | 75 | 72 |
| All prefixes | 86 | — | 86 | 95 |

The 2-bit four-prefix case touches all four prefixes, so a separate all-prefix row is not applicable.

### 12.3. Multi-generation write economics

A five-generation benchmark counts a page ID only once across the entire immutable page-store history, including pages that later become unreachable. It also encodes each new page with the actual page-store storage codec, so the byte figures include compression. These are index-page bytes only; they exclude pack payloads, dictionaries, manifests, and HEAD updates.

| Five-generation mutation pattern | Global new pages / bytes | 3-bit stable prefix | 4-bit stable prefix |
|---|---:|---:|---:|
| Rotating one-prefix updates | 377 / 4,936,486 B | 313 / 4,671,934 B | 284 / 4,616,779 B |
| Four-prefix updates | 417 / 5,061,925 B | 370 / 4,872,009 B | 346 / 4,757,095 B |
| All-prefix updates | 428 / 5,094,958 B | 430 / 5,088,541 B | 460 / 5,075,546 B |

The 2-bit layout produced 326 new pages / 4,728,690 B for rotating one-prefix updates and 425 / 5,068,466 B for four-prefix updates. Its four-prefix pattern covers all four of its prefix groups.

The stable layout's base-page byte premium is small: approximately 1.5 KB (2-bit), 2.7 KB (3-bit), and 6.1 KB (4-bit) over global packing at 100k entries. For repeated localized updates, the prefix layouts amortize that cost. For updates touching every prefix, the page-count advantage disappears; compressed bytes are effectively tied for 3-bit and 4-bit layouts.

### 12.4. Read amplification and cache behavior

The flat-root layouts retain the global tree's depth of 3 at 100k entries. Point lookups visit 3 pages in both layouts; bounded ranges visit 3 pages for one key, 4 for 32 keys, and 17 for 1,024 keys. A full-tree walk visits 1,331 pages for 2-bit/3-bit and 1,339 for 4-bit, versus 1,328 globally.

The snapshot's page LRU holds 128 decoded pages. At 100k, the stable layouts have 25, 25, and 33 internal pages respectively, so the entire internal working set fits. In the 4,096-query cache simulation, warmed misses were 0.946, 0.943, and 0.992 per lookup for 2-bit, 3-bit, and 4-bit layouts, versus 0.930 globally. This is a small cache penalty, not the 33% raw page-touch increase observed in the earlier four-level per-prefix-root experiment.

### 12.5. One-million-entry adaptive fanout

At one million entries, a flat root cannot point directly to every level-1 page: the root's 63-child limit is exceeded. The adaptive builder adds one level-2 page per prefix, preserving the global tree depth of 4.

| 1m layout | Base pages | Base internal pages | Root fanout | Depth |
|---|---:|---:|---:|---:|
| Global | 13,207 | 212 | 4 | 4 |
| Adaptive 2-bit | 13,208 | 213 | 4 | 4 |
| Adaptive 3-bit | 13,212 | 217 | 8 | 4 |
| Adaptive 4-bit | 13,220 | 225 | 16 | 4 |

For the same 32-record update concentrated in the first prefix:

| Layout | New pages | New internal pages | New compressed page bytes |
|---|---:|---:|---:|
| Global | 275 | 212 | 965,273 B |
| Adaptive 2-bit | 118 | 55 | 322,703 B |
| Adaptive 3-bit | 92 | 29 | 214,752 B |
| Adaptive 4-bit | 80 | 16 | 164,957 B |

The adaptive base premium is 1, 5, or 13 pages respectively, while the one-update write reduction is substantial. All three adaptive trees retain the same depth as the global tree.

The prototype's update timing is not a production comparison: it currently calls the existing global updater to preserve the leaf-page update behavior, then discards the rebuilt global internal pages and constructs the prefix layout. That redundant internal rebuild explains the higher prototype CPU time; a production implementation would need to path-copy/rebuild only the affected prefix groups. The byte/page counts are the relevant storage experiment, not the prototype's ns/op.\n\nThese measurements are benchmark evidence, not a production-layout decision. The experimental builders remain test-only. The next gates are the persisted snapshot round-trip, cache-pressure measurement above 100k entries, and—most importantly—a representative distribution of actual mutation locality. Until that workload distribution is measured, no prefix width should be selected for production.

### 12.6. Five-generation internal-level path-copy experiment

The internal path-copy prototype keeps the production leaf-update algorithm and the existing 77-record leaf-page capacity. It groups unchanged leaf-page references by a stable 5-bit ChunkID prefix and rebuilds only the affected internal prefix pages plus their ancestor root. If the aggregate number of level-1 pages exceeds the existing 63-child internal-page capacity, it adds one level-2 root per non-empty prefix and a common root above them. A single prefix crossing 63 leaf references does not by itself trigger the extra level; the decision is based on aggregate root fanout.

The five-generation benchmark starts from the same 100,000-record fixture for both layouts. Each generation inserts 32 new records in the same 5-bit prefix (160 insertions total); all 100,000 original locations remain unchanged. The benchmark counts a page ID only once across the full immutable page-store history and encodes each new internal page with the actual page-store storage codec.

| Five-generation result | Global internal rebuild | Stable internal path-copy |
|---|---:|---:|
| Base leaf pages | 1,306 | 1,306 |
| Base internal pages | 22 | 33 |
| Tree depth | 3 | 3 |
| Cumulative new internal pages | 115 | 15 |
| Cumulative compressed internal-page bytes | 445,452 B | 38,283 B |
| Original locations unchanged | 100,000 | 100,000 |
| New locations | 160 | 160 |

For this localized insertion workload, path copying reduces cumulative internal-page writes by 87.0% and compressed internal-page bytes by 91.4%. The test also compares the exact level-0 page-ID/content maps after every generation: global and path-copy layouts produce identical leaf pages, and no leaf page exceeds the existing 77-record capacity.

The production updater now delegates leaf-range work to `updateArchiveIndexV2ILeafPages`, which returns the updated immutable leaf pages and their ordered fence nodes without building internal levels. The global updater uses this helper before building its existing global internal tree; the experimental path-copy builder uses the same helper before building prefix-local internal levels. It therefore no longer performs and discards a global internal rebuild.

The five-generation CI benchmark smoke measured 445.6 ms for global rebuild and 409.7 ms for path-copy (one `-benchtime=1x` sample per layout). That single sample is 8.1% lower elapsed time for path-copy, but it is not a statistically stable throughput claim; repeated local benchmark runs are still needed before making a CPU-performance claim. The benchmark also reported 340,942,344 B/op versus 221,714,536 B/op allocated, respectively. The internal-page write counts and compressed bytes above are the stronger result because they are deterministic content-addressed storage accounting rather than timing samples.

The initial path-copy prototype also exposed a fanout-transition trap: wrapping every prefix as soon as one prefix exceeded 63 leaf references caused a one-time rewrite of otherwise unchanged prefixes (116 cumulative pages versus 115 globally). The corrected builder keeps all level-1 prefix pages directly below the root while aggregate fanout remains at most 63, and only adds the common second level when the root itself would overflow.

The result establishes that internal path copying can reduce cumulative writes without changing the existing leaf-page layout for this workload. It does not establish a production choice: the base internal-page footprint rises from 22 to 33 pages, and the workload tested here is deliberately localized. Broad-prefix, mixed-locality, deletion, and sustained-churn distributions still need measurement before selecting a production internal layout.
