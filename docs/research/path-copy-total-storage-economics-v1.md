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
