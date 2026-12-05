# Go-first MPT verifier prototype plan 0001

- Status: Initial Go adapter implemented; fixture tests, adversarial tests, race tests, and CI fuzz smoke pass. Not production-ready.
- Date: 2026-12-05
- Primary language: Go
- Initial verifier candidate: go-ethereum v1.17.11 `trie.VerifyProof`, behind a strict SolverNet adapter
- Test oracle: Alloy 0.9.9 source/API remains a possible independent differential reference, not a required production dependency
- Non-goal: Production light client, header/finality verifier, token-layout registry, or ZK circuit

## 1. Decision

Use Go for the MPT prototype. Do not introduce Rust solely to verify Ethereum Merkle-Patricia proofs.

**Reuse established machinery; innovate at the protocol boundary.** SolverNet should not write a new RLP parser, Keccak implementation, hex-prefix decoder, Patricia node walker, or trie proof engine when a mature Ethereum implementation already provides those primitives. The initial implementation should call the pinned Geth proof verifier and use its canonical Ethereum types/codecs wherever practical.

SolverNet-owned code should be deliberately narrow and bespoke:
- typed claim and verification-result models;
- strict fixture/request parsing and resource bounds;
- derivation and domain-binding of account/storage keys;
- proof-node admission policy (duplicates, conflicts, and exact consumption);
- authenticated account-first then storage verification orchestration;
- the exact empty-root compatibility case required by the pinned Geth version;
- capability, application-domain, chain-trust-profile, and disclosure-policy binding;
- stable error taxonomy, audit evidence, fuzz harnesses, and privacy boundaries.

The first milestone accepts bounded canonical fixture inputs, verifies account inclusion against a supplied state root, extracts the authenticated storage root, verifies storage inclusion or exclusion against that root, and distinguishes absence from zero balance.

We are borrowing Geth's established implementation, not asserting that every line has been independently audited for SolverNet's use. Pin the exact release, review the narrow call path and relevant security history, test the adapter adversarially, and measure the actual imported dependency closure. Geth's maturity reduces the amount of novel cryptographic code we own; it does not remove integration risk.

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

Build the smallest possible SolverNet-owned in-memory adapter implementing Geth's `ethdb.KeyValueReader`. Do not copy or fork Geth's trie algorithm.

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


## 10. Bespoke boundary and reuse policy

The design rule is **bespoke policy, borrowed cryptographic machinery**.

Do not implement these from scratch for the initial verifier:
- Keccak-256;
- RLP decoding/encoding;
- compact hex-prefix path decoding;
- MPT node traversal and child-reference rules;
- generic trie proof inclusion/exclusion logic.

Use the pinned Geth implementation and its established packages. SolverNet's custom code is limited to orchestration, policy, domain binding, strict input admission, result typing, resource limits, and tests around the integration.

The following remain genuine SolverNet design work:
- binding a claim to the capability digest and expected application domain;
- binding the state root to a separately authenticated ChainTrustProfile;
- proving account inclusion before trusting its storage root;
- defining exactly when storage absence can be interpreted as a zero value for a reviewed token layout;
- ensuring private balance and proof witnesses do not leak to the operator;
- defining accepted disclosure, replay, expiry, revocation, and resource-consumption semantics.

If Geth does not expose a needed property, first determine whether it belongs in a thin wrapper, a pre/postcondition, or a separate protocol layer. Do not fork the trie algorithm merely for stylistic ownership. A custom verifier is an exception requiring a written rationale, benchmark or integration evidence, independent vectors, differential tests, and explicit security review.


## 11. Initial implementation evidence (2026-12-05)

The first Go prototype now lives in `prototypes/mpt-go/`:
- `proofdb.go`: bounded, immutable proof-node database implementing Geth's `ethdb.KeyValueReader`; duplicate rejection; Keccak-addressed lookup; consumed-node accounting; unused-node rejection; explicit canonical empty-trie exclusion compatibility.
- `claim.go`: account-first verification, Geth RLP account decoding, Solidity mapping-slot derivation, storage-proof verification, positive-balance inclusion, and an explicit `StateExclusionOnly` result for absence.
- `proofdb_test.go`, `proofdb_adversarial_test.go`, `claim_test.go`: inclusion, non-empty exclusion, empty-root exclusion, malformed node, duplicate/unused nodes, bounds, zero-claim rejection, and both end-to-end synthetic fixtures.
- `proofdb_fuzz_test.go`: fuzzes the Geth-backed proof boundary for panic resistance.
- `.github/workflows/mpt-go.yml`: Go 1.25.0 hosted CI, race-enabled tests, 5-second fuzz smoke, dependency graph capture, module lock generation, and binary/package measurements.

Verified hosted run:
- Workflow run: https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47576617410
- Source commit: `bcffddcadec9a2529d41acd0356d8dea1016e631`
- Runner: Ubuntu 24.04.5, Go 1.25.0, linux/amd64, CGO_ENABLED=1.
- Unit tests: pass under `go test -race -count=1 ./...`.
- Fuzz smoke: pass; 273,283 executions in approximately 6 seconds, 3 newly interesting inputs (6 total corpus entries).
- Build: pass; smoke executable 6,902,824 bytes; root test binary 8,541,144 bytes.
- Dependency evidence: 221 compiled Go packages (including standard library), 179 modules in the selected module graph, 19 indirect requirements in the tidied module file, and 64 lines in `go.sum`. The module graph includes Geth's broad root-module requirements; this count is not a claim that every listed module is compiled into the smoke executable.
- `go.mod` and `go.sum` are committed and pin Geth v1.17.11 plus the resolved dependency checksums.

The end-to-end review caught and corrected an address-role bug in the first verifier orchestration draft. The state-trie account proof must use `keccak256(tokenAddress[20])`, because the authenticated account is the token contract whose account value contains the storageRoot and codeHash. The storage mapping preimage separately uses `abi.encode(userAccount,uint256(mappingSlot))`, followed by Keccak of the resulting 32-byte slot. The original fixtures were correct; the verifier API and tests now take token contract address and mapping owner as separate inputs. This distinction is documented in `test/fixtures/mpt/README.md`.

Current prototype bounds are deliberately provisional: 256 nodes, 4 KiB per node, 512 KiB combined proof bytes. They are not production limits. The adapter now requires a caller-supplied expected token code hash and rejects a mismatch against the authenticated token account. The trusted registry that supplies that code hash and mapping base slot, plus authenticated ChainTrustProfile binding, remain outside this prototype. No production header/finality verification, real-chain fixture, ZK privacy proof, operator privacy guarantee, independent Alloy differential run, license inventory, or vulnerability scan has been completed. The test harness now uses bounded strict JSON decoding (duplicate-key, unknown-field, non-object-root, and trailing-value rejection), canonical hex/decimal parsing, and hosted JSON Schema validation. This is fixture/test infrastructure, not yet a complete production request API.
