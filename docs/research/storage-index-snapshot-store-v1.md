# Immutable Chunk-Index Snapshot Store V1

**Status:** Local filesystem persistence prototype with atomic HEAD publication; CI runs 47725086665 and 47725226714 passed, including child-process termination at all four publication boundaries. Not a production database or authenticated availability system.

## On-disk layout

The store contains:
- HEAD: a fixed 104-byte versioned pointer containing the generation ID, root-page hash, and a domain-separated checksum;
- generations/<generation-id>/root.bin: the serialized 4 KiB root page;
- generations/<generation-id>/page-XXXXXXXXXX.bin: one serialized 4 KiB file per internal or leaf page.

The generation ID is a domain-separated SHA-256 digest over the root page and every page ID/page byte sequence in sorted page-ID order. Generation directories are immutable and content-addressed. Rewriting an identical index reuses the same generation.

Each page has its own 16-byte header, canonical zero padding, and 32-byte page checksum. DecodeChunkIndex validates the complete tree after every page has been decoded.

## Publication sequence

WriteIndexSnapshot performs a single-writer publication sequence:

1. Encode and validate the complete index tree.
2. Create a temporary generation directory.
3. Write root and page files; fsync every file.
4. fsync the temporary generation directory.
5. Rename the complete directory to its content-addressed generation name; fsync the generations directory.
6. Write and fsync a temporary HEAD pointer.
7. Atomically rename the temporary pointer to HEAD; fsync the store directory.

Readers only follow HEAD. Before the final pointer rename, the previous HEAD remains authoritative; a crash can leave an unreferenced generation but cannot make HEAD point to a partially written generation. After publication, the new generation is immutable and complete.

LoadIndexSnapshot verifies HEAD framing/checksum, root hash, generation digest, page checksums, page IDs, and complete-tree relationships before returning an index.

## Interruption tests

The test-only hook and a child-process os.Exit harness simulate interruption at four publication boundaries. The child-process tests bypass deferred cleanup, leaving staged/orphan files exactly as a terminated process would:
- after generation files and directory are synced;
- after the immutable generation directory is published;
- after the temporary HEAD file is synced;
- after HEAD is atomically published and its parent directory synced.

The first three cases must load the old generation. The final case must load the complete new generation. Additional tests cover identical-generation reuse, empty indexes, corrupt HEAD, corrupt root pages, missing pages, and unexpected generation files.

These are process-termination tests at application checkpoints, not kernel-crash or power-loss tests. They do not prove filesystem durability across every operating system and filesystem; SIGKILL and VM/filesystem fault injection remain future gates.

## Limits

- Single writer only; there is no inter-process lock or concurrent-writer conflict protocol.
- Old and orphaned generations are retained; no garbage collection or lifecycle pruning is implemented.
- Filesystem page files are read as whole 4 KiB objects; no mmap, batching, readahead, or cold-cache latency benchmark exists.
- HEAD and page checksums are unkeyed hashes. They detect accidental corruption but do not authenticate data against an adversary able to rewrite the store.
- The format is an experimental local storage layout, not a network protocol or consensus commitment.
- Directory fsync and atomic rename semantics must be validated on each target OS/filesystem before deployment.

## Reproduction

From sdk/go:

~~~sh
go test ./storagebench
go test -run TestIndexSnapshot -count=1 ./storagebench
~~~

## Next gates

1. Add multi-process writer coordination or explicitly enforce a single-writer process lock.
2. Add subprocess-kill and filesystem crash-injection tests, then validate fsync/rename behavior on Linux and macOS.
3. Add generation GC with a safe retention rule tied to active readers and rollback windows.
4. Measure cold-cache page reads, write amplification, snapshot build cost, and p50/p95/p99 latency.
5. Add authenticated root commitments and a separate data-availability/recovery design before treating index pages as trustless history.
