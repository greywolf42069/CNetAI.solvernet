# Go-first MPT verifier prototype plan 0001

- Status: Initial Go adapter implemented; fixture tests, adversarial tests, race tests, and CI fuzz smoke pass. Not production-ready.
- Date: 2026-12-05
- Primary language: Go
- Initial verifier candidate: go-ethereum v1.17.11 `trie.VerifyProof`, behind a strict SolverNet adapter
- Test oracle: EthereumJS MPT v10.1.3 is selected as an independent test-only differential oracle; Alloy 0.9.9 remains optional research, not a production dependency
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

The upstream Geth v1.17.11 module declares Go 1.25.0 as its minimum and has a broad repository-wide dependency graph. The pinned Go 1.27.4 CI run measured 236 compiled Go packages (including standard library), 179 modules in the selected module graph, 19 indirect requirements, 64 go.sum lines, a 7,863,872-byte smoke executable, and a 9,568,672-byte test binary. The 179-module graph includes Geth's broad root go.mod requirements; it is not the set of modules all linked into the smoke binary. Compile time has not yet been recorded.

The initial go-licenses v2.0.1 report is preserved as a CI artifact. It classifies the Geth module root as GPL-3.0 because it selects COPYING, while the exact imported library source paths outside cmd carry LGPL-3.0 headers and Geth's README states the library/non-cmd boundary is LGPL-3.0. The report also marks the SolverNet module Unknown because the repository has no LICENSE file. This discrepancy and the unresolved project license are documented in docs/research/MPT-GO-LICENSE-REVIEW-0001.md.

Govulncheck v1.10.0 source mode and built-binary mode both reported no known vulnerabilities for the pinned Go 1.27.4 build. The scan is point-in-time evidence and must be rerun after dependency/toolchain changes. The adapter has 27 passing unit tests, race detection, go vet, schema validation, and a short fuzz smoke; these do not replace independent review.

The remaining long-term gates are to finalize licensing/notices, review Geth's proof decoder and security-fix history, measure real proof distributions, and maintain the source/binary vulnerability scans. If the dependency or license footprint becomes unsuitable, first seek a narrower supported way to consume established Go primitives. A custom trie verifier is an exception requiring a concrete unmet requirement, independent vectors, differential testing, and explicit security review. Do not copy Geth code without preserving its license obligations.

## 7. Required tests

Positive:
- current single-leaf token-contract account inclusion;
- current single-leaf storage inclusion returning raw scalar RLP `0x2a`;
- account inclusion followed by canonical empty-storage exclusion;
- non-empty trie exclusion once that fixture is added.

Negative:
- wrong state root;
- wrong token-contract account key;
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

The Go prototype lives in `prototypes/mpt-go/`, with a module path aligned to this public repository:
`github.com/greywolf42069/CNetAI.solvernet/prototypes/mpt-go`.

- `proofdb.go`: bounded, immutable proof-node database implementing Geth's `ethdb.KeyValueReader`; duplicate rejection; Keccak-addressed lookup; consumed-node accounting; unused-node rejection; missing-child classification; exact canonical empty-trie/empty-proof compatibility. The empty root constant is unexported, and non-empty proofs against it are rejected.
- `claim.go`: explicit `MappingClaim` input model; token-contract account inclusion first; Geth RLP account decoding; authenticated code-hash comparison against a caller-pinned expected hash; user mapping-entry derivation from a mapping base slot; storage inclusion/exclusion; typed claim statuses; combined proof bounds; uint256 checks; nested proof error categories preserved through the claim adapter; expected balances are snapshotted before verification.
- `proofdb_node_shapes_test.go`: valid hashed-branch traversal and extension paths with embedded branch/leaf nodes. Go-generated RLP roots are pinned to independently generated EthereumJS roots.
- `strict_json.go` and `encoding.go`: bounded JSON parsing with duplicate-key/unknown-field/trailing-value/non-object-root rejection, 64-level nesting bound, invalid UTF-8 rejection, and canonical lowercase hex/unsigned-decimal parsing.
- Go tests: 41 unit tests across proof, node-shape, adversarial, claim, JSON, encoding, the shared collateral canonical-ABI vector, the complete application/operation/data/policy/capability composition vector, and blinded opening mutation checks; one proof-adapter fuzz target.
- Independent oracle: `test/reference/mpt-oracle/` runs EthereumJS MPT v10.1.3 against both synthetic fixtures, a shared non-empty exclusion vector, and independently encoded hashed-branch/embedded-extension vectors. The npm lockfile is committed.
- `.github/workflows/mpt-go.yml`: Go/Geth pins, Node/npm oracle, gofmt, race tests, go vet, fixture JSON Schema validation, Go and npm dependency evidence, source and binary vulnerability scans, fuzz smoke, and build measurements.

Verified hosted run:
- Workflow run: https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47586606150
- Source commit: `6649040ed478f1bae4b4d68b4006accd38d7cbd0`
- Runner: Ubuntu 24.04.5, Go 1.27.4, linux/amd64, CGO_ENABLED=1; Node 26.14.0 / npm 11.21.3 for the independent oracle.
- Go unit tests: 41/41 pass under `go test -race -count=1 ./...`.
- `go vet ./...`: pass.
- Both synthetic fixtures: Draft 2020-12 JSON Schema validation pass; strict fixture decoding and end-to-end tests pass.
- EthereumJS differential oracle: both fixture account/storage checks, shared non-empty exclusion, hashed-branch inclusion, and embedded-extension inclusion pass. The canonical empty-root/empty-proof case is handled through the documented narrow adapter because EthereumJS v10.1.3's proof helper reports a missing-node error for that exact combination.
- Cross-language roots: hashed branch `0x535df6b268df8f90be93a34d0fc19315581a29315b4ec2cfa0ab5fe3b95a4b2c`; embedded extension `0x0fc9034c342f6791e5e994a57a9edf1b8cab16abb49efd167d6a66cbdb7b06f5`. Geth RLP and EthereumJS RLP independently produce these same roots.
- npm audit: zero vulnerabilities in the locked EthereumJS test-oracle dependency tree.
- Fuzz smoke: pass; four independent fuzz targets passed: proof 178,711 executions; strict JSON 33,901; hex decoder 131,037; canonical uint parser 230,740. Counts are per target, not additive security coverage..
- Build: pass; smoke executable 7,863,968 bytes; root test binary 9,782,264 bytes.
- Go dependency evidence: 236 compiled Go packages (including standard library), 179 modules in the selected module graph, 19 indirect requirements, and 66 lines in `go.sum`. The module graph includes Geth's broad root-module requirements; it is not a claim that every listed module is linked into the smoke executable.
- License inventory: `go-licenses` v2.0.1 report generated and preserved as a workflow artifact. It exposes a Geth root-license classification discrepancy and the still-unlicensed SolverNet module; see `docs/research/MPT-GO-LICENSE-REVIEW-0001.md`.
- Vulnerability scan: `govulncheck` v1.10.0 source mode and built-binary mode both report no known vulnerabilities for this build. This is point-in-time evidence, not a security guarantee.

The address roles are explicit: the state-trie account proof uses `keccak256(tokenAddress[20])`, because the authenticated account is the token contract whose account value contains the storageRoot and codeHash. The storage mapping preimage separately uses `abi.encode(userAccount,uint256(mappingBaseSlot))`, then Keccak-hashes the resulting 32-byte mapping entry to form the secure storage-trie key. The original synthetic fixtures were correct; the first Go orchestration draft had conflated the token contract and mapping-owner addresses. The verifier API and tests now keep them separate.

Current provisional bounds are 256 nodes combined, 4 KiB per node, 512 KiB combined proof bytes, 4 MiB JSON input, and 64 JSON nesting levels. These are not production limits; real proof distributions and hostile-input measurements are still required. The adapter requires an expected token code hash and checks it against the authenticated token account, but the trusted registry that supplies that hash and mapping base slot remains outside this prototype. The independent EthereumJS corpus is still synthetic-only; no authenticated real-chain fixture, production header/finality verification, ZK privacy proof, operator privacy guarantee, independent security review, or final license decision has been completed.
