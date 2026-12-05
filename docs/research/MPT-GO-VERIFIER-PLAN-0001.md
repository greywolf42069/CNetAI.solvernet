# Go-first MPT verifier prototype plan 0001

- Status: Selected prototype direction; implementation not yet started
- Date: 2026-12-05
- Primary language: Go
- Initial verifier candidate: go-ethereum v1.17.11 `trie.VerifyProof`, behind a strict SolverNet adapter
- Test oracle: Alloy 0.9.9 source/API remains a possible independent differential reference, not a required production dependency
- Non-goal: Production light client, header/finality verifier, token-layout registry, or ZK circuit

## 1. Decision

Use Go for the MPT prototype. Do not introduce Rust solely to verify Ethereum Merkle-Patricia proofs.

The immediate goal is a small, auditable verifier that:
- accepts only bounded, canonical fixture inputs;
- verifies account inclusion against a supplied state root;
- extracts the authenticated storage root from the account value;
- verifies storage inclusion or exclusion against that authenticated root;
- distinguishes absence from a zero balance;
- rejects malformed, duplicated, conflicting, missing, and unused proof nodes;
- is easy to fuzz and run in hosted CI.

Go is a reasonable fit because Ethereum's reference client and the current candidate verifier are Go. The implementation can use the exact Geth proof logic while keeping SolverNet-specific input policy in a narrow adapter. This avoids creating a second custom MPT parser before we have evidence that one is necessary.

This decision is about language and prototype shape, not a claim that Geth's package is small, dependency-light, or automatically production-safe.

## 2. Exact upstream implementation reviewed

- Project: go-ethereum
- Version: `v1.17.11`
- Release commit: `8f1cb1550562e2066276b9b815af025758e03926`
- File: `trie/proof.go`
- Function: `trie.VerifyProof(rootHash common.Hash, key []byte, proofDb ethdb.KeyValueReader) ([]byte, error)`
- Package documentation: https://pkg.go.dev/github.com/ethereum/go-ethereum@v1.17.11/trie
- Exact source: https://github.com/ethereum/go-ethereum/blob/8f1cb1550562e2066276b9b815af025758e03926/trie/proof.go

The function:
- receives the already-secure-trie key bytes; it does not hash the account address or Solidity mapping slot for the caller;
- resolves each hashed node by Keccak hash through `ethdb.KeyValueReader`;
- decodes the traversed nodes and returns the raw trie value for inclusion;
- returns `nil, nil` for a valid non-empty-trie absence path;
- does not by itself enforce that every supplied proof node was used, because its database interface exposes lookups rather than the complete original proof list.

## 3. Geth empty-root exception

Geth v1.17.11's `VerifyProof` attempts to retrieve the root node from the proof database. It therefore reports a missing-root-node error for the canonical empty trie root with an empty proof.

Upstream PR #36322, opened 2026-12-04, proposes handling this case:
https://github.com/ethereum/go-ethereum/pull/36322

SolverNet's adapter must explicitly handle the narrow canonical case before calling Geth:
- root equals the canonical Ethereum empty trie root;
- proof-node list is empty;
- expected outcome is exclusion.

Return a typed `VerifiedAbsent` result only for that exact combination. Reject an inclusion expectation against an empty trie. Reject an empty proof for any non-empty root. Do not patch Geth locally or silently treat arbitrary missing-root errors as absence.

This adapter behavior is protocol logic and must have direct tests. Revisit it if a later pinned Geth release fixes the upstream behavior; retain the regression test even after removing the workaround.

## 4. Strict proof database adapter

Build a small in-memory proof database implementing `ethdb.KeyValueReader`.

Before verification:
1. Parse and bound the raw fixture node vector.
2. Reject empty node blobs where not explicitly permitted by the canonical empty-root case.
3. Compute legacy Ethereum Keccak-256 for every raw node.
4. Reject duplicate raw nodes.
5. Reject any same-hash/different-bytes collision (cryptographically infeasible under Keccak-256, but still a structural invariant).
6. Build a map from node hash to immutable copied bytes.
7. Track every requested hash in the reader.
8. Invoke `trie.VerifyProof`.
9. Require that every supplied node was requested/consumed by the traversal; reject unused extras.
10. Preserve missing-node, malformed-node, and value-mismatch outcomes as typed errors.

The proof reader must not mutate or return shared mutable backing arrays. Keep node-count, per-node-size, total-proof-size, and JSON-size limits in the fixture adapter. Numeric production limits remain open until measured against real proof distributions and hostile-input tests.

A key subtlety: Geth's reader may request a node more than once in future implementations. Consumption accounting should track requested hash membership, not assume one request per node.

## 5. Verification pipeline

For the balance-inclusion fixture:

1. Strictly parse fixture and all fixed-width fields.
2. Recompute account trie key as `keccak256(address[20])`; compare with fixture's derived metadata.
3. Verify account proof against `stateRoot` using the raw secure-trie key.
4. Canonically decode the returned account RLP into exactly four fields: nonce, balance, storageRoot, codeHash.
5. Compare authenticated storageRoot and codeHash against fixture metadata.
6. Recompute Solidity mapping slot as `keccak256(abi.encode(account,uint256(slot)))`; compare with fixture metadata.
7. Recompute storage trie key as `keccak256(bytes32(mappingSlot))`; compare with fixture metadata.
8. Verify storage proof against the storageRoot extracted from the authenticated account.
9. Canonically decode the returned storage scalar RLP and compare the uint256 to the expected balance.

For the empty-storage exclusion fixture:
1. Verify the account inclusion first.
2. Extract the storageRoot from the authenticated account RLP.
3. Require it to equal the canonical empty trie root.
4. Require an empty storage proof vector.
5. Return an explicit `VerifiedAbsent` / `StateExclusionOnly` result.
6. Do not convert that result to a zero collateral balance. Application semantics must separately establish that the specific storage slot is a conventional balance mapping whose absence means zero.

The fixture's precomputed derived values are assertions to recompute, not trusted verifier inputs.

## 6. Geth dependency size and licensing gate

The upstream Geth v1.17.11 module declares Go 1.25.0 and a broad repository-wide dependency graph. Its `go.mod` includes many unrelated node/runtime packages. Go's lazy module loading may avoid building every package, but we have not yet measured the actual dependency closure, compile time, binary size, or license inventory for importing `trie`, `crypto`, `common`, `ethdb`, and `rlp`.

Before accepting this as the long-term production dependency:
- build the isolated module with exact Geth version and a committed `go.sum`;
- record actual downloaded modules and compiled package graph;
- record build time and binary size on hosted Linux;
- inventory licenses and notices for the actual transitive graph;
- run dependency vulnerability scanning;
- review the Geth proof decoder and its security fixes at the pinned tag;
- fuzz the adapter and proof verifier with malformed nodes.

If the actual dependency closure is too broad, or its licensing/build footprint is unsuitable, do not switch back to Rust automatically. Evaluate a small standalone Go verifier against the Ethereum execution specifications and Geth differential tests, with an explicit security-review gate. Do not copy Geth code without preserving its license obligations.

## 7. Required tests

Positive:
- current single-leaf account inclusion;
- current single-leaf storage inclusion returning raw scalar RLP `0x2a`;
- account inclusion followed by canonical empty-storage exclusion;
- non-empty trie exclusion once that fixture is added.

Negative:
- wrong state root;
- wrong account key;
- wrong expected account RLP;
- mutated account node;
- wrong authenticated storage root;
- wrong storage key;
- wrong expected storage scalar;
- mutated storage node;
- omitted root or child node;
- duplicate raw node;
- same hash with conflicting bytes (synthetic test double at reader boundary);
- extra unused node;
- truncated and malformed RLP;
- non-canonical RLP integer;
- malformed hex and wrong fixed-width fields;
- empty proof against non-empty root;
- empty root with inclusion expectation;
- empty root with non-empty proof;
- proof node and aggregate-size limit violations.

Fuzz targets:
- fixture decoder and fixed-width hex parser;
- proof database construction and duplicate/collision checks;
- account RLP decoder;
- storage scalar RLP decoder;
- Geth proof verifier wrapper with arbitrary node vectors and keys.

Every fuzz target must have deterministic resource bounds. No panics on malformed input. A panic is a test failure, not an acceptable error path.

## 8. Independent differential testing

Keep Alloy source/API as an optional independent oracle for synthetic fixture cross-checking, but do not require a Rust toolchain in the primary build.

If a Rust oracle is later used, it belongs in a separate scheduled or release-validation workflow. It must not be a runtime dependency and must not block ordinary Go developer workflows.

Geth and Alloy agreeing is useful but not sufficient: both must receive independently derived keys and expected values. Maintain independent vectors for:
- legacy Keccak-256;
- account secure-trie key derivation;
- Solidity mapping slot derivation;
- storage secure-trie key derivation;
- account RLP;
- storage scalar RLP.

## 9. Exit conditions

The Go prototype milestone is complete only when:
- both committed fixtures pass;
- every negative test rejects with a stable category;
- no panic occurs on mandatory malformed-input and fuzz regression cases;
- exact Geth version, Go toolchain, go.mod, and go.sum are committed;
- fixture JSON Schema validation passes;
- dependency graph, license inventory, and build size are recorded;
- hosted CI passes against the exact commit.

No real-chain authenticity, consensus/finality verification, production readiness, or privacy guarantee is implied by this milestone.
