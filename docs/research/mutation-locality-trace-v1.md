# Privacy-safe mutation-locality trace format v1

**Status:** capture specification only. Do not enable collection until the data owner approves deployment controls and retention. This is an aggregate storage-research trace, not an execution, transaction, or user-activity log.

## Goals

Estimate touched-prefix count, changed-record distribution, inserts/deletes/location changes, coarse changed-byte volume, and whether locality persists across generations—without retaining record identifiers, keys, payloads, transactions, users, peers, or exact operational timelines.

## Required record shape

One record represents one completed generation window. This JSON is illustrative; bands and ordinal rules are fixed by schema version.

~~~json
{
  "schema": "solvernet.mutation-locality.v1",
  "dataset_class": "state-index",
  "window": "2026-12-14T16Z",
  "generation_ordinal": 42,
  "entry_count_band": "1m-2m",
  "prefix_bits": 5,
  "prefix_bucket_count": 32,
  "touched_bucket_count": 7,
  "insert_count_band": "17-64",
  "delete_count_band": "17-64",
  "location_change_count_band": "5-16",
  "changed_stored_bytes_band": "64k-256k",
  "per_bucket_summary": {
    "p50_changed_records_band": "5-16",
    "p90_changed_records_band": "17-64",
    "max_changed_records_band": "17-64",
    "gini_band": "0.5-0.6",
    "entropy_band": "1.5-2.0"
  },
  "suppressed_bucket_count": 3,
  "capture_complete": true
}
~~~

## Prefix calculation and aggregation

1. Derive a short-lived prefix bucket from the existing index key using the configured prefix width (initial research setting: 5 bits / 32 buckets).
2. Keep only an in-memory counter per bucket and operation class during generation processing.
3. Discard the key, full identifier, digest, and per-record association immediately after incrementing the counter.
4. At generation close, calculate only aggregate statistics: touched-bucket count, coarse operation-count bands, p50/p90/max bands, and optional coarse inequality/entropy bands.
5. Apply small-cohort suppression before serialization. Never emit bucket-level counts below the configured minimum cohort size; fold them into one suppressed/other aggregate. Initial minimum: 20 changes per bucket. If suppression erases the signal, widen the observation window rather than lowering the threshold.
6. Serialize only the aggregate record. Never serialize prefix labels or exact per-bucket counts.

The bucket function must be stable within a dataset class and schema version for comparable aggregates. Do not publish prefix values or salts. If stable cross-generation bucket identity is unnecessary, use a per-window secret mapping and emit only distribution statistics. If stable identity is needed, keep the mapping local and never export it.

## Allowlisted fields

- Schema version and coarse dataset class.
- Coarse time window (hour or day), monotonically increasing generation ordinal.
- Entry-count band, prefix width, configured bucket count, touched-bucket count.
- Coarse insert, delete, and location-change count bands.
- Coarse changed-byte band; no exact payload or per-record size.
- Coarse p50/p90/max, entropy, or Gini bands calculated in memory.
- Suppression count and completeness/error flag.
- Optional coarse implementation version only if it cannot identify a host or deployment.

## Prohibited fields

- Raw keys, chunk IDs, hashes, prefixes, salts, or stable per-record pseudonyms.
- Before/after locations, pack IDs, offsets, lengths, filenames, page IDs, or page contents.
- Payload bytes, calldata, transaction hashes, addresses, signatures, witness material, state values, or application fields.
- User, wallet, tenant, peer, host, IP, device, process, or account identifiers.
- Exact timestamps, request order, per-operation event streams, stack traces, or arbitrary free-form labels.
- Small-cohort per-bucket counts that could reveal rare activity.

Hashing identifiers is not anonymization here. A stable hash remains linkable and is prohibited.

## Aggregation, retention, and access

- Aggregate locally in memory per generation. No per-record event queue, disk spool, or remote telemetry stream.
- Export only schema-validated aggregate records after suppression.
- Default retention: raw aggregate records 30 days; derived cohort summaries 90 days. Delete earlier when the research question is answered.
- Do not retain per-host or per-tenant partitions. Pool across at least 5 independent sources before external sharing; suppress cohorts failing this threshold.
- Do not join with transaction, wallet, application, or user telemetry.
- Restrict access to storage research owners; audit access to aggregate data, not identifiers.
- Schema changes and retention extensions require explicit review and a new version. No indefinite retention by default.
- Collection is opt-in at deployment/configuration boundary and disabled by default.

## Validation and misuse controls

- Unit-test that serialized records contain only allowlisted fields and reject unknown fields.
- Property-test that changing identifiers and payload bytes while preserving aggregate bucket counts produces byte-identical output.
- Test that suppressed buckets never leak exact low counts.
- Test bounded record size, valid bands, monotonic generation ordinals, and coarse timestamps.
- Keep a negative fixture containing synthetic secrets and assert none appear in serialized output.
- Do not use this trace for individual attribution, fraud scoring, behavioral profiling, or operational surveillance.

## Interpretation limits

This trace measures aggregate prefix locality, not semantic state importance, payload compression, archive retention, filesystem allocation, or write amplification. It cannot establish path-copy safety or economic superiority. Join outputs to the total-storage model only at cohort/workload-class level, preserving schema version and assumptions.

## Promotion gate

No path-copy promotion and no leaf-layout change until:
1. A real trace is collected under this specification with approval and suppression controls.
2. Trace coverage and sampling bias are documented.
3. Total-storage accounting measures payload, all retained leaf/internal pages, manifests, dictionaries, HEAD, filesystem allocation, and peak publication space.
4. Repeated controlled-host measurements show no unacceptable latency, memory, recovery, or write-amplification regression.
5. The decision is explicitly reviewed.
