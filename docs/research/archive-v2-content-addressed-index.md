# V2 content-addressed index: format and experiment plan

**Status:** pure-codec and in-memory tree prototype implemented; not an on-disk format commitment. V1 and the current V2 flat-reference format remain unchanged. No default switch, migration, or cutover is authorized.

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
- `archive_index_v2i_lookup.go`: point lookup with page-hash verification, descending-level checks, and selected-path fence checks. Full-tree validation remains the required snapshot-open trust boundary; point lookup alone is not a substitute for it.
- `archive_index_v2i_records.go`: conversion from V2 pack locations into compact leaves while preserving the predecessor dictionary prefix and appending new pack IDs deterministically.
- `archive_index_v2i_generation.go`: canonical fixed-width `SLIM` generation manifest and `SLIH` HEAD codecs. The manifest binds the V2 archive generation, predecessor V2I generation, root page ID, dictionary hash/size, entry/page counts, and tree depth; generation IDs are content-derived.
- `archive_index_v2i_store.go` and `archive_index_v2i_persist.go`: durable content-addressed page and dictionary objects, immutable generation manifests, and atomic V2I HEAD publication. Publication holds the archive lock across staging and HEAD replacement so GC cannot delete not-yet-reachable objects. Crash-before-HEAD artifacts are reusable on retry.
- `archive_index_v2i_snapshot.go`: leased snapshots pin both the V2 payload generation and V2I metadata generation. Open validates the manifest/head hashes, dictionary, complete reachable tree, tree dimensions, V2 generation match, and every V2I leaf against the exact V2 location table. Reads use V2I point lookup before content-ID-checked V2 pack reads.
- `archive_index_v2i_gc.go`: page/dictionary/generation reachability GC. It retains the current ancestry depth and active leases, validates every retained tree/dictionary/payload reference before deletion, and preserves pages shared by retained roots.
- `archive_generation_v2_gc.go`: V2 pack GC now treats every extant V2I generation as a reference to its associated V2 archive generation. Run V2I GC before V2 pack GC to remove old V2I roots and then reclaim their now-unreferenced payload packs.
- Tests cover codec round trips/corruption, decoder fuzz seeds, multi-level trees, deterministic roots, cross-generation page reuse, page-store idempotence and symlink defense, generation/head checksums, V2I publication and snapshot reads, V2/V2I head mismatch, active leases, shared-page retention, corruption fail-closed behavior, and coordinated V2I/V2 pack reclamation.

V2I remains experimental. V1 and current V2 defaults are unchanged. No migration, default switch, or cutover is authorized.

## 11. Verification and remaining implementation boundary

### Verified CI

- Runs #605 (push) and #606 (pull request) passed on corrected V2I codec/tree baseline `9df4a06`; both Linux test and macOS archive jobs succeeded.
- Runs #613/#614 passed on page-store code `51d0ea6`; Linux test/race/vet/benchmark gates and macOS archive job succeeded.
- Runs #625/#626 passed the V2I generation-manifest/HEAD codec tests.
- Runs #628/#629 passed the V2I publication code build and existing test suite.
- Runs #649/#650 passed V2I page/generation GC tests on Linux.
- Run #652 passed the complete Linux gate, including test, race, vet, all benchmark smoke steps, and standard-library-only dependency check.
- Runs #654/#655 passed after restoring the workflow to exactly one Linux job and one macOS job. The macOS test selection now includes V2I tests.
- The V2-to-V2I GC coordination change and its additional integration tests are newer than #655; runs #656–#659 are the relevant in-flight verification set. Do not treat #655 as validation of those later commits.

An intermediate workflow-edit commit produced run #653 failure because the YAML command was unterminated and the macOS job duplicated. That workflow was replaced with a canonical single-Linux/single-macOS definition; #654/#655 verified the repair. This was a CI configuration regression, not a Go test failure.

### Important publication and GC semantics

V2 and V2I still have separate HEAD files. The V2 generation is committed first; V2I publication then commits its manifest and V2I HEAD. A crash or failure between those commits leaves a detectable V2/V2I generation mismatch, and V2I snapshot open fails closed. There is not yet a single atomic HEAD that commits both layers together.

After the first V2I generation is established, each subsequent V2 generation must be followed immediately by its V2I generation: the publisher checks that the predecessor V2 generation equals the archive generation named by the current V2I manifest. Skipping V2I publication for an intermediate V2 generation is rejected rather than silently creating a discontinuous index lineage.

GC order is:
1. `PruneArchiveIndexV2IGenerations(baseDir, keep)`
2. `PruneArchivePackV2Generations(baseDir, keep)`

V2 pack GC preserves every V2 archive generation still named by an extant V2I generation, including old roots not in the V2 HEAD ancestry retention window. After V2I GC removes those old V2I manifests, a subsequent V2 pack GC can reclaim their V2 generations and packs. Active V2I snapshots hold both leases.

### Explicitly not complete

- Fault-injection/crash-recovery tests for every V2I publication boundary (page staging, dictionary staging, manifest directory publication, and V2I HEAD rename).
- A single atomic publication commitment spanning V2 payload references and V2I metadata; current two-HEAD behavior is fail-closed but may temporarily make the V2I view unavailable after a crash.
- Path-copying; current construction rebuilds the full logical tree and measures exact page-byte reuse.
- A direct-pack-ID 80-byte leaf control and full apples-to-apples V1/V2/V2I workload replay.
- Stable repeated latency distributions, cold-cache page I/O, range traversal cost, and long-running fuzz campaigns.
- A production cutover plan, migration, or default selection.

The append-only dictionary intentionally preserves historical entries. Pack liveness is determined by actual leaf references reachable from retained roots, not dictionary membership. V2I snapshots must continue to acquire leases under the shared publication lock before exposing pages or packs. Any future format change must preserve full-tree validation on snapshot open and fail closed on a missing page, dictionary mismatch, archive-generation mismatch, or lease acquisition failure.
