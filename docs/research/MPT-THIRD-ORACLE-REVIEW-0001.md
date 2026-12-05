# MPT third-oracle review 0001

- Status: Candidate assessed; not selected or pinned
- Date: 2026-12-05
- Scope: Assess `ethereum-triedb` 0.1.1 / Parity `trie-db` as a supplemental independent verifier for the synthetic MPT corpus
- Decision: Retain as a conditional test-only candidate. Do not add it to the prototype yet.

## 1. Decision summary

The `ethereum-triedb` 0.1.1 crate is a real independent implementation path: it supplies an EIP-1186 `TrieLayout` for Parity's `trie-db`, then reconstructs a partial database from supplied proof nodes and lets `TrieDB` perform keyed lookups. It is not a wrapper around Alloy or Geth.

It is worth retaining as a possible third differential implementation, especially because the current Geth v1.17.11 oracle has a known empty-trie exclusion gap. However, it is not yet an acceptable oracle for SolverNet because:

- the crate was published in 2024 and depends on an older Parity trie stack;
- its public API is a partial-trie database adapter, not a narrow proof-verification API with an explicit inclusion/exclusion result;
- its `StorageProof` constructor deduplicates nodes into a `BTreeSet`, which can erase duplicate-input evidence before verification;
- its documentation and in-tree test demonstrate account inclusion, not the complete hostile-input, exclusion, empty-root, and strict-container behavior we require;
- the empty-root behavior has not been executed against our fixture.

The right next action is a small isolated experiment only after the Alloy adapter exists. Do not add this dependency to the main runtime, and do not weaken corpus policy to accommodate its API.

## 2. Exact source provenance and package metadata

Crate:
- Name/version: `ethereum-triedb 0.1.1`
- License: Apache-2.0
- Repository: `polytope-labs/hyperbridge`
- Crate source VCS commit: `3e68bda4d40aa1b07467c62b46f1420b27785788`
- Source path within that repository: `modules/trees/ethereum`
- Published Cargo metadata: `trie-db ^0.28.0`, `hash-db ^0.16.0`, `memory-db ^0.32.0`, `parity-scale-codec ^3.1.3`, `primitive-types ^0.12.0`, and `rlp ^0.5.1`; optional `tiny-keccak ^2.0.2` and `hash256-std-hasher ^0.15.2`.

The exact source commit is recorded in the published crate's `.cargo_vcs_info.json`. The source implementation inspected at that commit includes:
- `src/lib.rs`: `EIP1186Layout`, its RLP node codec association, and Keccak hasher;
- `src/storage_proof.rs`: `StorageProof`, its `BTreeSet<Vec<u8>>` representation, and conversion to `MemoryDB`;
- `src/tests.rs`: one account inclusion example using `TrieDBBuilder`, `trie.get(&key)`, and account RLP decoding.

References:
- Crate README/source: https://docs.rs/crate/ethereum-triedb/0.1.1/source/README.md
- Published Cargo metadata: https://docs.rs/crate/ethereum-triedb/0.1.1/source/Cargo.toml
- Published source VCS metadata: https://docs.rs/crate/ethereum-triedb/0.1.1/source/.cargo_vcs_info.json
- Exact source commit, crate root: https://github.com/polytope-labs/hyperbridge/tree/3e68bda4d40aa1b07467c62b46f1420b27785788/modules/trees/ethereum
- Storage proof source: https://github.com/polytope-labs/hyperbridge/blob/3e68bda4d40aa1b07467c62b46f1420b27785788/modules/trees/ethereum/src/storage_proof.rs
- Tests: https://github.com/polytope-labs/hyperbridge/blob/3e68bda4d40aa1b07467c62b46f1420b27785788/modules/trees/ethereum/src/tests.rs

## 3. What is genuinely independent

The crate implements the Ethereum trie layout using Parity's `trie-db` abstractions and a Keccak hasher. Its verifier path is materially different from both current candidates:

- Alloy walks an ordered sequence of RLP nodes and checks the next supplied node against the expected child reference.
- Geth resolves child references through a hash-indexed proof database.
- Parity `trie-db` reconstructs a partial database from the supplied nodes and performs a normal trie lookup using the EIP-1186 layout.

That difference is useful for differential testing. It is not a proof of correctness: all three implementations still need independent tests for key derivation, RLP canonicality, account/storage semantics, and hostile input.

## 4. Important API behavior and caveats

### 4.1 Proof construction loses duplicate evidence

`StorageProof` stores nodes as `BTreeSet<Vec<u8>>`. `StorageProof::new` therefore deduplicates byte-identical nodes. A caller that feeds raw fixture nodes directly into this constructor cannot later determine whether the input contained duplicate nodes.

SolverNet must validate duplicates and conflicting node-hash entries against the original fixture vector **before** constructing a `StorageProof`. Do not delegate strict input-container policy to this API.

### 4.2 Node order is not preserved

The proof object stores a set, and its iterator is explicitly not guaranteed to follow a meaningful proof-path order. This is acceptable for a hash-addressed partial database, but means it cannot independently validate the original proof path ordering or prove that the supplied proof vector was minimal.

### 4.3 Unused proof nodes are not necessarily rejected

A partial database may contain nodes that are never traversed by the requested lookup. The wrapper must separately enforce the corpus's exact-node/unused-node policy. A successful `trie.get` alone must not be interpreted as proof that every supplied node was necessary.

### 4.4 Inclusion/exclusion semantics need an explicit wrapper

The in-tree example calls `trie.get(&key).unwrap().unwrap()`, demonstrating inclusion. A missing key may be represented by `Ok(None)`, but the wrapper must distinguish that from a database/decoder error and test both non-empty exclusion and empty-root exclusion. Do not map `None` to zero balance.

### 4.5 Empty-root behavior remains unverified

The crate exposes an empty `StorageProof` and documents that it can prove only trivial statements about an empty set of key-value pairs. That documentation is not sufficient evidence that the exact `TrieDBBuilder` lookup path accepts the canonical Ethereum empty trie root with an empty proof and returns exclusion.

Run a dedicated fixture test before counting this as a useful answer to Geth PR #36322. The test must assert the exact canonical empty root, empty node set, expected lookup key, and explicit `None` result. If it fails or panics, record that as a candidate limitation; do not patch it locally to manufacture agreement.

## 5. Comparison with Alloy and Geth

| Dimension | Alloy 0.9.9 | Geth v1.17.11 | ethereum-triedb 0.1.1 |
|---|---|---|---|
| Core model | Ordered proof-path verifier | Hash-keyed proof database | Partial trie database + lookup |
| Implementation lineage | Alloy Rust | Go Ethereum | Parity trie-db |
| Inclusion | Explicit expected raw value | Returns raw value | `trie.get` returns optional value |
| Exclusion | Explicit expected `None` | Returns nil for ordinary non-empty absence | Expected through lookup `None`; wrapper not yet tested |
| Empty root | In-tree test accepts empty-root exclusion | Known gap tracked in PR #36322 | Not yet tested |
| Duplicate input | Ordered input can be checked by adapter | Wrapper must check before DB construction | Constructor deduplicates byte-identical nodes |
| Extra unused nodes | Ordered verifier should reject trailing unrelated nodes | May ignore unused DB entries | May remain unused in partial DB |
| Role | Primary Rust verifier candidate | Isolated Go differential oracle | Conditional third test-only oracle |

Alloy's exact v0.9.9 `verify_proof` source has also been rechecked. Its empty-trie branch accepts either an empty proof iterator or the canonical RLP empty-string node when the root equals `EMPTY_ROOT_HASH` and expected value is `None`; it rejects a claimed inclusion. This is source inspection, not yet a SolverNet test result.

## 6. Conditional experiment plan

After the isolated Alloy adapter is present, create a separate test-only experiment that:

1. Pins `ethereum-triedb = 0.1.1` exactly and commits the resulting lockfile.
2. Records the resolved `trie-db`, `hash-db`, `memory-db`, codec, RLP, and primitive-types versions and license inventory.
3. Validates raw fixture nodes for duplicates, hash collisions, and malformed encodings before passing them into `StorageProof`.
4. Runs the positive synthetic account proof and storage proof through `TrieDBBuilder` independently.
5. Runs non-empty exclusion and the empty-storage-root exclusion fixture; require `Ok(None)`, not an error or panic.
6. Mutates root, key, node bytes, node omission, and storage root; require errors or a different explicit result, never a false inclusion.
7. Tests duplicate and unrelated-node inputs at the wrapper boundary, because `StorageProof` itself may erase or tolerate them.
8. Runs under panic-catching only as a diagnostic; the production acceptance condition is no panic and deterministic typed failure.
9. Compares raw returned values before account/storage RLP interpretation.

Do not count the oracle as independent evidence for the Ethereum key derivation if the harness computes the key once and feeds the same result to every implementation. Key derivation needs its own independent vectors/reference implementation.

## 7. Dependency and maintenance assessment

The old dependency family is the main cost. The package is small, but it brings Parity's trie stack and older foundational crates. The version's age does not itself prove insecurity; it does mean the current maintenance and advisory state must be checked before use.

No complete advisory scan has been performed for this crate or its resolved graph. No dependency has been added to SolverNet. No Rust code has been built. No fixture has been run through it. No empty-root behavior is claimed.

The experiment is worthwhile only if the value of a third implementation outweighs the dependency and maintenance cost. If the prototype can use a minimal direct `trie-db` integration without the EIP-1186 adapter's older dependency surface, assess that alternative separately; do not assume it is automatically safer or smaller.

## 8. Current decision

- Keep Alloy 0.9.9 as the provisional primary Rust verifier.
- Keep Geth v1.17.11 as a test-only differential oracle for the cases it correctly handles; preserve its known empty-root exception.
- Retain `ethereum-triedb` 0.1.1 as a conditional third oracle, not a selected dependency.
- First implement and run the Alloy adapter against both committed synthetic fixtures. Then decide whether the Parity experiment provides enough additional assurance to justify its dependency graph.
- Do not start production MPT code, ZK implementation, or real-chain claims based on this research alone.
