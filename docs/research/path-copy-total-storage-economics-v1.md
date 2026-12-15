# Path-copy versus global rebuild: total-storage model v1

**Status:** research accounting model only. No production format, layout, or retention policy is selected.

## Accounting boundary

The previous comparison counted only serialized internal index pages. This model separates:

| Component | Accounting rule | Current evidence |
|---|---|---|
| Payload | Stored bytes in immutable packs retained by the selected retention policy | 96-byte-per-entry fixture assumption; not a real pack measurement |
| Leaf pages | Encoded stored leaf pages retained across generations, deduplicated only on exact content identity | Not yet emitted by replay harness |
| Internal pages | Initial internal pages plus unique new internal pages across five generations | Measured |
| Manifests | Exact encoded retained generation manifests | Encoder exists; not included in replay output |
| Dictionary | Exact encoded retained pack dictionaries, deduplicated only when byte-identical | Encoder exists; not included in replay output |
| HEAD | Current HEAD and any retained historical HEAD files | One current HEAD is the scenario assumption |
| Filesystem allocation | Per-file allocation slack | Parameterized; filesystem-specific |
| Filesystem metadata | Per-file inode/dentry/journal and directory allowance | Parameterized, not a portable constant |

This is retained logical file footprint, not SSD/NAND write amplification. Filesystem journaling, copy-on-write, compression, sparse files, allocator fragmentation, and device-level amplification need separate measurement.

## Formula

Let P=payload, L=leaf pages, I=internal pages, M=manifests, D=dictionaries, H=HEAD, and F=filesystem allocation slack plus metadata:

~~~text
T = P + L + I + M + D + H + F
~~~

For matched global/path-copy replays, use a common-cost term C=P+L+M+D+H+F only for components proven equal. Then:

~~~text
T_global = C + I_global
T_path_copy = C + I_path_copy
total_saving = (I_global - I_path_copy) / T_global
~~~

The current replay proves identical final leaf pages, but not identical historical leaf-file inventories or full retained file counts. Thus C is currently a sensitivity parameter, not a measured total.

## Payload lower bound and sensitivity scenarios

For this first sensitivity calculation, assume 96 stored bytes per base entry: 1,000,000 entries = 96,000,000 payload bytes. This is a modeling input, not a measured payload total from the mutation replay. Add 96 bytes per inserted record retained in the five-generation replay. This is not a claim about real payload size or deletion reclamation.

The table adds 0, 32, or 160 MB of additional common cost to the modeled payload. These are sensitivity points, not measured leaf-page, manifest, dictionary, or filesystem values.

### 1M-entry baseline workloads

| Workload | Internal-only reduction | Payload-only total reduction | +32 MB common | +160 MB common |
|---|---:|---:|---:|---:|
| Mixed-prefix | 65.25% | 3.056% | 2.319% | 1.181% |
| Broad-prefix | 17.78% | 0.896% | 0.681% | 0.347% |
| Localized deletion | -0.01% | ~0% | ~0% | ~0% |
| Broad deletion | 1.39% | 0.031% | 0.023% | 0.012% |

### 1M-entry sensitivity workloads

| Workload | Internal-only reduction | Payload-only total reduction | +32 MB common | +160 MB common |
|---|---:|---:|---:|---:|
| Prefix spread 1/32 | 79.42% | 4.086% | 3.105% | 1.583% |
| Prefix spread 4/32 | 71.00% | 3.680% | 2.796% | 1.426% |
| Prefix spread 16/32 | 37.59% | 1.896% | 1.440% | 0.734% |
| Prefix spread 32/32 | 5.14% | 0.267% | 0.203% | 0.103% |
| 32 changes/generation | 72.56% | 3.704% | 2.814% | 1.435% |
| 128 changes/generation | 69.96% | 3.479% | 2.642% | 1.347% |
| 512 changes/generation | 69.28% | 3.503% | 2.662% | 1.358% |
| 2,048 changes/generation | 65.19% | 3.142% | 2.388% | 1.219% |

Percentages use measured internal-page bytes and modeled common costs, rounded to three decimals. The sensitivity payload adds 96 bytes per insert: 320 inserts for each fixed-128-change prefix-spread case; 80, 320, 1,280, and 5,120 inserts for mutation intensities 32, 128, 512, and 2,048. Baseline mixed-prefix adds 124 inserts; broad-prefix adds 320; deletion-only workloads add none.

## Filesystem allocation model

For an explicit retained-file inventory:

~~~text
F = sum(round_up(file_size, allocation_unit) - file_size)
    + file_count * metadata_bytes_per_file
    + directory_allowance
~~~

Record filesystem, mount options, allocation unit, file count by class, directory count, and whether each metadata allowance is measured or assumed. Run at least 4 KiB and 16 KiB allocation-unit scenarios. Include page files, payload packs, sidecars, dictionaries, manifests, and HEAD. Count temporary publication files separately as peak publication space, not retained storage.

## Required work for a complete measured comparison

1. Extend replay output to emit all unique retained page bytes by level across all generations.
2. Emit exact encoded manifest, dictionary, and HEAD bytes plus retained-file counts per generation.
3. Build identical payload pack inventories for both layouts and verify byte identity.
4. Calculate allocation slack from actual file sizes under named filesystem parameters; separately measure peak temporary publication space.
5. Report current/live footprint, retained-history footprint, and peak publication footprint separately.
6. Run repeated controlled-host trials; deterministic byte counts do not establish latency or memory behavior.

## Decision

The synthetic result suggests path-copy can reduce the internal-page component under localized mutations. With the modeled 96 MB payload floor, the total-footprint benefit falls to roughly 0–4.1% before unmeasured leaf, manifest, dictionary, and filesystem costs. Broadly distributed changes reduce it to roughly 0.1–0.3% in the shown scenarios. This does not justify a production choice. Promotion remains blocked on complete component accounting and a representative real mutation trace.


## Measured replay component subtotal (1M-entry synthetic fixture)

CI run #1123 on commit `4bfc9399a5f997a3efa53bd4c44256149b7ddef4` emitted the missing leaf and payload fields for the four baseline mutation distributions. The fixture assigns 96 stored bytes to each base entry; this is now an exact measured fixture total (96,000,000 B), but remains a synthetic payload assumption rather than production payload evidence. Encoded leaf-page bytes are measured using the actual V2I page storage encoder.

| Workload | Base leaf B | Five-gen new leaf B | Base payload B | New payload B | Global internal lifetime B | Path-copy internal lifetime B | Global measured subtotal B | Path-copy measured subtotal B | Reduction |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| Mixed-prefix | 40,520,390 | 601,100 | 96,000,000 | 11,904 | 4,718,101 | 1,639,612 | 141,851,495 | 138,773,006 | 2.170% |
| Broad-prefix | 40,520,390 | 1,068,925 | 96,000,000 | 30,720 | 5,095,703 | 4,189,610 | 142,715,738 | 141,809,645 | 0.635% |
| Localized deletion | 40,520,390 | 61,633 | 96,000,000 | 0 | 938,903 | 938,955 | 137,520,926 | 137,520,978 | -0.00004% |
| Broad deletion | 40,520,390 | 983,501 | 96,000,000 | 0 | 2,153,784 | 2,123,779 | 139,657,675 | 139,627,670 | 0.021% |

The subtotal is `base leaf + five-generation new leaf + base payload + five-generation new payload + lifetime internal pages`. It excludes manifests, dictionaries, HEAD, temporary publication files, filesystem allocation slack, and filesystem metadata. It is therefore a more complete measured replay subtotal than the earlier internal-only comparison, but is not total retained disk footprint. Global and path-copy leaf/payload values match in these four fixtures.

CI run #1123 was a single smoke execution. The byte counts are deterministic for the fixture; timing and memory figures are not statistical estimates. The 1M sensitivity benchmark has also been updated to report leaf and payload metrics, but that follow-up commit still requires CI verification.


## 1M retained-file and named-filesystem allocation projection

This section closes the previously omitted metadata and file-data allocation terms for the four baseline replay shapes. It is deliberately labeled a **format-backed filesystem projection**, not a claim that the 1M path-copy benchmark itself publishes a complete V3 archive. The benchmark currently builds V2I trees in memory; the file inventory below projects those measured trees into the repository's existing V2/V3 persistence encodings.

### Exact retained logical components

- V2I pages: exact stored-byte totals and page counts from the 1M replay benchmark in CI run #1123, commit `4bfc9399a5f997a3efa53bd4c44256149b7ddef4`.
- Payload: 96,000,000 B base payload plus the measured inserted payload (96 B per inserted record). The eight base pack indices receive 125,000 records each; the replay uses one added pack index (8) for inserted records across the five generations.
- Pack reference sidecars: the actual `SLPR` encoding is 16-byte header + 80 bytes per location + 32-byte checksum. Thus each base pack sidecar is 10,000,048 B; the single aggregate inserted-pack sidecar is 48 + 80 × inserted-record-count.
- V2I generation metadata: six retained 192-byte manifests (base plus five generations), two content-addressed dictionaries retained: 304 B for the base eight-pack generation and 336 B after the first insertion (16-byte header + 8 or 9 × 32-byte IDs + 32-byte checksum), plus one 104-byte V2I HEAD.
- V3 archive metadata: six retained 160-byte manifests and one 104-byte V2 HEAD.
- The metadata subtotal is therefore 6 × 192 + 304 + 336 + 104 + 6 × 160 + 104 = **2,960 B across 16 files**. This assumes the benchmark's one stable added pack index; it does not model five distinct newly-created pack IDs/dictionaries.

### Logical retained totals

| Distribution | Global page files | Path-copy page files | Global logical retained B | Path-copy logical retained B | Path-copy reduction |
|---|---:|---:|---:|---:|---:|
| Mixed-prefix | 14,466 | 13,789 | 221,864,807 | 218,786,318 | 1.388% |
| Broad-prefix | 14,888 | 14,907 | 222,744,730 | 221,838,637 | 0.407% |
| Localized deletion | 13,251 | 13,297 | 217,524,270 | 217,524,322 | -0.000024% |
| Broad deletion | 13,851 | 14,032 | 219,661,019 | 219,631,014 | 0.0137% |

These totals include base + five-generation unique V2I page bytes, base + inserted payload bytes, eight base `.refs` sidecars plus the one aggregate inserted-pack sidecar where applicable, and the retained V2I/V3 manifests, dictionaries, and HEADs. The base sidecars contribute 80,000,384 B (8 × 10,000,048 B). The inserted sidecar is 9,968 B for mixed-prefix and 25,648 B for broad-prefix; deletion workloads add none.

### Named-host allocated file data

I materialized the above inventory shape on host `b8d625ceb4a3` and measured each file's `st_blocks × 512` after allocating its extents. Host: Linux 6.18.64 x86_64, glibc 2.41. Filesystem: **overlayfs**, reported block size **4,096 B**, mount `rw,relatime,index=off,metacopy=off`. The page-file count and aggregate stored bytes are the CI-measured values; page-file sizes were distributed across nonempty files no larger than 4,096 B, which preserves the measured aggregate and yields the same 4 KiB data-block allocation for every page file. Base payload was represented as eight 12,000,000-byte pack files; inserted payload as one pack file; sidecars and metadata used their exact encoded lengths. Directory/inode/dentry/journal metadata is not included.

| Distribution | Global allocated B | Path-copy allocated B | Path-copy allocated reduction |
|---|---:|---:|---:|
| Mixed-prefix | 235,372,544 | 232,599,552 | 1.178% |
| Broad-prefix | 237,137,920 | 237,215,744 | -0.0328% |
| Localized deletion | 230,371,328 | 230,559,744 | -0.0818% |
| Broad deletion | 232,828,928 | 233,570,304 | -0.3184% |

The allocated-data calculation includes 4 KiB rounding for each page, pack, sidecar, manifest, dictionary, and HEAD file. It excludes filesystem metadata and transient publication staging. These are measured allocations for a synthetic inventory on the named overlayfs host, not a measurement of a live SolverNet store or a claim about ext4/APFS/ZFS/SSD behavior.

### Boundary and decision

This is now a substantially fuller, format-backed accounting of the **synthetic V2I path-copy replay**, including retained V2I/V3 metadata and a named-host allocated-data projection. It is not a complete end-to-end V3 publication benchmark: the 1M replay harness does not actually publish the V2/V3 generations, materialize the pack files and `.refs` sidecars, or measure their per-generation lifecycle. The one-added-pack assumption follows the replay's single added pack index; a production-like five-generation publisher may create distinct pack IDs and dictionaries, and must be measured directly before treating these figures as final retained-store totals. Directory/inode metadata and transient peak publication space also remain unmeasured.

The results reduce the apparent mixed-prefix advantage from 2.170% at the prior component subtotal to 1.388% logical retained bytes and 1.178% allocated file data on this host. Broad-prefix falls to 0.407% logical and slightly negative allocated file data; deletion shapes are flat or worse. **This does not justify a production format change. Path-copy remains experimental.** The sole external evidence gate remains a privacy-approved representative mutation-locality trace; the remaining internal accounting gap is to run the same four 1M shapes through the actual V3 publisher and inventory its real per-generation packs, sidecars, dictionaries, manifests, HEADs, and staging files on controlled named filesystems.
