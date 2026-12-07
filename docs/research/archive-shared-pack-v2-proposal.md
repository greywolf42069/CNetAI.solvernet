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