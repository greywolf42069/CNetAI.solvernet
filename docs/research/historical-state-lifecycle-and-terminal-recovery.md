# Research: Historical State Lifecycle and Terminal-Chain Recovery

**Status:** Open architecture research. No retention policy or pricing rule is adopted.
**Date:** 2026-12-06

## Problem statement

A chain that has operated for years accumulates several kinds of data with very different future value. Treating every historical transaction, trie node, witness, application payload, and current-state object as if it needed the same retention guarantees makes storage growth unnecessarily expensive.

A ten-year-old transaction can remain historically accepted without requiring the entire historical trie to stay online forever. But acceptance alone does not mean the transaction can be independently re-executed, its historical state queried, or its effects reconstructed. The lifecycle policy must state which guarantees survive each transition.

This research separates **historical truth**, **execution replay**, **state recovery**, **proof verification**, and **payload availability**. They are different products with different retention costs.

## Data classes and guarantees

| Data class | Minimum purpose | What pruning it removes |
|---|---|---|
| Canonical headers and finality evidence | Establish canonical ordering and accepted history | Nothing may be removed if the chain still claims independently verifiable history |
| Transaction bodies | Recover exact submitted intent and re-run execution | Without bodies, transaction-hash inclusion may remain provable, but full transaction inspection/replay may not |
| Receipts and logs | Preserve recorded execution outcomes and event history | Does not independently prove that execution was correct |
| Runtime/fork rules and code | Reproduce historical interpretation and execution | Without them, replay may be impossible or ambiguous |
| State snapshots and trie nodes | Answer historical state queries and bootstrap recovery | Pruning removes direct historical state access; headers/state roots alone do not restore values |
| Witnesses and intermediate execution data | Verify or reproduce selected transitions without full archival state | Pruning increases reliance on alternate proof systems or full replay |
| Application/private payloads | Preserve application-specific content | May have independent expiry, privacy, legal, and user-retention requirements |

A state root is a commitment, not a compressed copy of the state. Keeping a root while deleting every value and proof path preserves a commitment but not state availability.

## Lifecycle model

Age should make data eligible for a lifecycle transition; age alone must never authorize deletion.

Proposed states:
1. **Hot:** immediately queryable and execution-ready.
2. **Warm:** retained in lower-cost storage with ordinary retrieval latency.
3. **Cold archive:** retained in compact immutable form; retrieval may be slower and separately priced.
4. **Evidence-only:** retain the canonical commitments and the minimum evidence needed for the explicitly declared verification service. This does not promise historical state queries or arbitrary replay.
5. **Expired:** payload bytes may be deleted only after all configured retention, dispute, legal, and user obligations are satisfied. Expiration must leave an auditable lifecycle event and must not silently rewrite canonical history.

The policy is multidimensional. Transaction-body retention, state-snapshot retention, witness retention, private payload retention, and proof retention must be independently configurable. A single `delete_after_days` field is insufficient.

## Terminal failure and chain closure

A chain entering terminal failure should not be treated as an ordinary age-based archival event. It needs an explicit closure record that binds at least:
- chain identity and terminal status;
- last accepted height and block hash;
- final state root and any retained checkpoint roots;
- consensus/finality evidence for the terminal head;
- active execution-profile and fork-rule identifiers;
- canonical asset-supply/accounting commitments where applicable;
- retention-policy version and the data classes covered by the closure;
- archive manifest commitments and declared availability guarantees.

The chain may stop accepting transactions while its history remains verifiable. A terminal status must not imply that all old data can be discarded. The closure certificate establishes **which history is final**; the retention manifest establishes **which historical services remain available**.

## The proposed 60% hard-state threshold

The suggested 60% threshold is an investigation parameter, not a proven recovery guarantee.

Before assigning meaning to it, define the denominator. Candidate interpretations include:
- 60% of raw historical state bytes;
- 60% of state keys or accounts;
- 60% of a weighted recovery-critical state set;
- 60% of the dependency closure needed for a declared class of queries or recovery operations.

These are not interchangeable. Byte coverage can be high while a few missing dependencies make a state root unreconstructable. Key-count coverage can hide very large values or missing code. A partial set of trie nodes is not necessarily a usable partial trie.

A safer definition is **service-specific recovery coverage**:

`coverage(S) = retained_or_reconstructable_required_units(S) / all_required_units(S)`

where `S` is a declared service, such as selected account queries, receipt verification, or a particular state-recovery procedure. Every required unit must be dependency-closed or have a separately verified reconstruction path.

A 60% threshold can be evaluated as a **partial-service or discounted-retention tier** only after the service and denominator are specified. It must never be described as full chain recovery. Full state reconstruction requires 100% of the necessary dependency closure, or a proven alternate method that supplies the missing information.

Open questions:
- Is 60% a minimum archive-retention target, a recovery-coverage target, or a price-tier boundary?
- Is the coverage measured by bytes, logical records, dependency closure, or weighted utility?
- Which services are still promised below 100%?
- What is the failure behavior when a retained dependency is missing or corrupt?

## Lifecycle pricing model

Pricing should reflect the service and cost actually supplied, not merely the age of an object. Candidate cost dimensions:
- retained bytes by data class and redundancy level;
- expected retention duration and expiration policy;
- retrieval latency/SLO and expected request volume;
- proof-generation and verification work;
- repair bandwidth and replica maintenance;
- privacy/key-management obligations;
- required independence of archival operators;
- dependency-closure cost for the declared recovery service.

A policy can discount evidence-only storage relative to hot state service, but it must not price a weak guarantee as if it were full recovery. Pricing parameters should be versioned and committed into canonical history; changes apply prospectively or through an explicit epoch transition, never by silently changing old retention promises.

No token, fee schedule, storage market, or specific 60% price is selected by this note.

## Required adversarial experiments

1. Build old-chain fixtures where a small missing dependency invalidates a much larger apparent percentage of retained state.
2. Compare byte coverage, key coverage, and dependency-closed service coverage.
3. Attempt selected historical queries, receipt verification, transaction replay, and state reconstruction after each lifecycle transition.
4. Corrupt or remove archive objects and verify that the system reports unavailable evidence rather than fabricating successful recovery.
5. Crash during lifecycle transitions; verify that policy state, archive manifests, and canonical commitments cannot disagree.
6. Exercise terminal closure with delayed finality, reorg attempts, missing archive replicas, and policy changes during shutdown.
7. Measure storage, retrieval, proof, and repair costs separately for each data class.

## Decision gates

Do not implement automatic pruning until:
- service guarantees and data-class dependencies are specified;
- lifecycle transitions are versioned and committed;
- closure/finality evidence is independently verifiable;
- manifests are authenticated and atomically published;
- retention and expiry are tested under crash and corruption;
- the 60% parameter has a precise denominator and a demonstrated service guarantee.

The intended outcome is not to preserve every byte forever. It is to preserve exactly the evidence and data needed for the guarantees SolverNet continues to make, and to state honestly when a guarantee has expired.
