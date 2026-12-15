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



## Correction: retained V3 totals and filesystem allocation are not yet measured

The preceding projection section is withdrawn as an end-to-end V3 result. Its assumptions do not match the actual publisher topology and it must not be used for a format decision.

### Why the earlier projection was invalid

1. The 1M path-copy replay is an in-memory V2I tree fixture. Its base records use eight synthetic pack indices (0–7), while all five generations' inserted records use one synthetic index (8). This does not represent the V3 publisher, which writes one new content-addressed pack per publication and carries forward predecessor pack references.
2. The V3 format uses one authoritative generation manifest and one `ARCHIVE_HEAD_V2` lineage. It does not retain a second set of six 192-byte V2I manifests plus a second V2I HEAD alongside six V3 manifests. The earlier metadata total double-counted obsolete metadata.
3. The V3 publisher writes one `.refs` sidecar per newly materialized pack. Treating all five generations' inserted records as one aggregate sidecar loses per-file allocation rounding and does not represent per-generation pack retention.
4. The prior allocated-byte table described a synthetic distribution of aggregate page bytes into files, not actual per-page encoded files published by the V3 store. No reproducible host command/output or per-file `stat` inventory was preserved with that result. The claimed host allocation figures are withdrawn; they are not evidence.

### What remains measured

The 1M synthetic replay component subtotal from CI run #1123 on commit `4bfc9399a5f997a3efa53bd4c44256149b7ddef4` remains valid for its stated scope: actual encoded V2I page-byte accounting, 96,000,000 B of synthetic base payload, inserted payload lengths, and internal-page lifetime bytes. It is not a retained V3 store measurement.

The V3 persistence harness in `sdk/go/storagebench/archive_v3_economics_test.go` does perform actual publication and inventories real page, pack, sidecar, dictionary, manifest, and HEAD files. Its existing cross-generation economics fixtures are small mutation-corpus cases; they do not yet replay the 1M path-copy distributions.

### Required next experiment

Build a publisher-compatible 1M fixture with actual 96-byte chunk preimages and content IDs, then run the same five-generation mutation sequences through actual V3 publication. The experiment must preserve the true per-generation pack IDs and `.refs` sidecars, append-only dictionary evolution, page objects, six retained generation manifests, and the single current HEAD. It must inventory actual retained files after publication and separately record peak staging files before cleanup. The global and path-copy variants must use byte-identical chunk contents and mutation sets; only the internal-page layout may differ.

For allocated space, measure the actual resulting per-file inventory on a named host/filesystem using `st_blocks × 512`, and record the exact per-file sizes, file counts by class, mount details, and allocation unit. Do not infer per-file sizes by splitting aggregate bytes.

### Decision and blockers

**No complete 1M V3 retained-storage total or named-filesystem allocation result is currently established.** The earlier projected totals and allocation table are withdrawn. The measured 1M replay subtotal remains useful component evidence, but it cannot be promoted into a full archive comparison by adding guessed metadata.

Path-copy remains experimental; no production format change is justified. The next internal development gate is the publisher-compatible 1M replay/inventory harness described above. The sole external evidence gate remains a privacy-approved representative mutation-locality trace. The PR remains draft and unmerged.
