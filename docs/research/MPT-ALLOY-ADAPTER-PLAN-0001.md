# Alloy MPT adapter implementation plan 0001

- Status: Superseded on 2026-12-05 by the Go-first decision in `docs/research/MPT-GO-VERIFIER-PLAN-0001.md`; retained as historical design research, not the active implementation plan
- Date: 2026-12-05
- Historical candidate: `alloy-trie 0.9.9`
- Scope: First isolated Rust adapter for the two committed synthetic fixtures
- Non-goal: Production verifier, authenticated-header verifier, token-layout verifier, or ZK circuit

## 1. Exact upstream API confirmed

The exact release-tag source inspected is:
- Alloy tag: `v0.9.9`
- Commit: `407071f900e672ac295a289b05514c7726f485bb`
- File: `src/proof/verify.rs`
- Blob: `d54ec6babdf29835945987fb6c9d0f298e4bd9bd`

The public function signature is:

```rust
pub fn verify_proof<'a, I>(
    root: B256,
    key: Nibbles,
    expected_value: Option<Vec<u8>>,
    proof: I,
) -> Result<(), ProofVerificationError>
where
    I: IntoIterator<Item = &'a Bytes>,
```

The expected value is the raw trie leaf value:
- `Some(raw_value)` means inclusion with exact byte equality.
- `None` means verified exclusion.

The caller supplies the secure-trie key as nibbles. The function does not derive the account or storage key for the caller.

The proof iterator is an ordered sequence of borrowed `alloy_primitives::Bytes` values. Preserve fixture order. Do not sort the ordered proof vector or convert it to a set.

Source: https://github.com/alloy-rs/trie/blob/407071f900e672ac295a289b05514c7726f485bb/src/proof/verify.rs

## 2. Required adapter boundary

The first crate should be isolated under `prototypes/mpt-rust`, not added to a production workspace or runtime.

Suggested modules:
- `fixture.rs`: strict fixture deserialization and hex parsing; preserve original arrays.
- `keys.rs`: independently recompute account key, mapping slot, and storage trie key.
- `proof.rs`: thin wrapper around Alloy's proof verifier; no custom MPT decoder.
- `account.rs`: canonical account RLP decoding into nonce, balance, storageRoot, and codeHash.
- `storage.rs`: canonical storage scalar RLP decoding and uint256 comparison.
- `error.rs`: stable SolverNet-level error categories, preserving the underlying Alloy error for diagnostics without dumping proof bytes.

Keep the first adapter small. Do not implement Geth or Parity integration in the same crate until Alloy's fixture path is green.

## 3. Verification order

For each fixture:

1. Parse and validate fixture metadata and raw proof-node arrays.
2. Recompute `accountTrieKey = keccak256(address[20])`; compare to the declared derived value.
3. Convert the 32-byte key to nibbles exactly once.
4. Verify the account proof against the fixture stateRoot, with the expected raw account RLP supplied as `Some` only after strict fixture checks establish the intended expectation.
5. Decode the authenticated account RLP canonically; extract storageRoot and codeHash.
6. Compare extracted storageRoot and codeHash to the fixture's derived metadata.
7. Recompute `mappingSlot = keccak256(abi.encode(account, uint256(slot)))`; compare to declared derived value.
8. Recompute `storageTrieKey = keccak256(bytes32(mappingSlot))`; compare to declared derived value.
9. Convert the storage key to nibbles exactly once.
10. Verify storage proof against the storageRoot.
11. For `balance-inclusion`, compare the returned raw leaf value to the expected storage scalar RLP, decode canonically, and compare the uint256.
12. For `state-exclusion-only`, require explicit verified exclusion and return an exclusion outcome. Do not synthesize a zero balance.

Important: do not trust the fixture's precomputed derived fields as inputs to verification. Recompute them and compare. Likewise, the account RLP must be obtained from the verified proof result, not merely read from the fixture metadata.

## 4. Empty trie behavior confirmed in source

Alloy v0.9.9's `verify_proof` has an explicit early branch for:
- an empty proof iterator; or
- a single RLP empty-string node.

It accepts only when:
- root equals `EMPTY_ROOT_HASH`; and
- expected value is `None`.

It returns a value-mismatch error for an inclusion expectation and a root-mismatch error when the root is not the canonical empty root.

This confirms the intended API behavior by source inspection. It does not yet mean SolverNet's empty-storage fixture has passed: the fixture must be run through the adapter and its account proof must first authenticate that empty storage root.

## 5. Strictness wrapper requirements

Alloy's ordered verifier checks that each supplied node matches the expected next node and rejects trailing material after a terminal result. The adapter must still enforce protocol-level limits and metadata integrity before calling it.

Required pre-verification checks:
- even-length lowercase hex, exact prefix policy;
- fixed 32-byte roots/keys and 20-byte addresses;
- no duplicate raw nodes;
- no conflicting Keccak node hashes;
- bounded node count, per-node bytes, aggregate proof bytes, and JSON size;
- valid claimMode/expectation combinations;
- no implicit conversion of absence to zero;
- no production trust claim from TEST_FIXTURE_HEADER.

Do not select numeric resource limits until measured against a representative corpus and hostile-input analysis. For the first synthetic test, limits may be deliberately generous and marked as test-only, but must not be described as production policy.

## 6. First test suite

Positive:
- single-leaf account inclusion;
- single-leaf storage inclusion returning raw scalar RLP `0x2a`;
- account inclusion followed by storage exclusion under the authenticated canonical empty storage root.

Negative:
- wrong state root;
- wrong account key;
- wrong expected account RLP;
- mutated account node;
- wrong storage root;
- wrong storage key;
- wrong expected storage scalar RLP;
- mutated storage node;
- missing account node;
- missing storage node;
- extra node after terminal proof;
- duplicate node before adapter normalization;
- state-exclusion fixture presented as balance-inclusion;
- empty root with an inclusion expectation;
- empty proof against a non-empty root.

Preserve Alloy upstream regressions:
- #180: in-place extension with non-branch child returns an error rather than panicking.
- #192: oversized compact leaf/extension paths reject rather than panic.

A catch-unwind test can detect a panic in the prototype test process, but the required behavior is deterministic typed rejection. Do not turn panic-catching into a production security boundary.

## 7. Dependency and reproducibility gate

Before the crate is accepted:
- use exact dependency versions, not floating semver ranges;
- resolve and commit a project-owned Cargo.lock;
- include only the runtime dependencies actually required by the adapter;
- record the exact Rust toolchain and target;
- run cargo fmt --check, cargo clippy with warnings reviewed, and cargo test;
- run JSON Schema validation against both fixtures;
- archive the test log and lockfile hash;
- add CI that tests the crate independently from the Huff workflow.

The Alloy release crate metadata requires Rust 1.85 and depends on alloy-primitives 1.x, alloy-rlp 0.3.9-compatible, and nybbles 0.4-compatible, among other focused runtime dependencies. The adapter's direct pins and transitive lock must be selected from the exact resolver output; do not guess patch versions from broad Cargo constraints.

## 8. Exit condition

The first implementation milestone is complete only when:
- both current fixtures pass the adapter;
- all negative cases reject with stable categories;
- no panic occurs on the mandatory malformed-input cases;
- fixture schema validation passes;
- lockfile and source commit are recorded;
- hosted CI passes against that exact commit.

No cross-client agreement, production readiness, real-chain authenticity, or privacy guarantee is implied by this milestone.


## 9. Superseded direction

On 2026-12-05, SolverNet selected a Go-first MPT prototype to avoid introducing Rust solely for proof verification. This plan remains useful as an exact Alloy API and independent differential-oracle reference, but it is no longer the active implementation plan.

The active plan is `docs/research/MPT-GO-VERIFIER-PLAN-0001.md`. No Rust crate, Cargo workspace, or Rust runtime dependency should be created for the initial MPT milestone. A separate Rust oracle may be considered later only if it materially improves independent differential assurance.
