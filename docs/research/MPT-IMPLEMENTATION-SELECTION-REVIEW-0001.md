# MPT implementation selection review 0001

- Status: Historical comparison; Rust-first and Geth-as-oracle decisions superseded on 2026-12-05
- Date: 2026-12-05
- Scope: Historical Rust-vs-Go candidate comparison; current Go-first decision is documented in `docs/research/MPT-GO-VERIFIER-PLAN-0001.md`
- Historical candidates: alloy-trie 0.9.9; go-ethereum trie package v1.17.11
- Non-goal: This is not a security audit or a claim that either project is vulnerability-free

## Current decision (supersedes the historical decision below)

- Primary implementation: Go adapter over go-ethereum v1.17.11 `trie.VerifyProof`.
- Independent test-only oracle: EthereumJS MPT v10.1.3, with a committed npm lockfile and CI differential vectors.
- No Rust runtime dependency is required for the MPT prototype.
- Alloy 0.9.9 remains optional research/third-oracle material, not the active implementation or required CI dependency.
- The Go adapter owns SolverNet policy, resource bounds, exact proof-node consumption, typed outcomes, account-first orchestration, code-hash comparison, and empty-root compatibility. Geth owns the established Ethereum trie/RLP machinery.
- Current implementation and evidence: `docs/research/MPT-GO-VERIFIER-PLAN-0001.md`.
- Current independent oracle and limitations: `docs/research/MPT-GO-DIFFERENTIAL-ORACLE-REVIEW-0001.md`.

## 1. Historical decision (superseded)

Select **alloy-trie 0.9.9** as the provisional Rust implementation candidate for the ordinary MPT verifier prototype.

Select **go-ethereum v1.17.11 trie.VerifyProof** as an independent Go differential oracle in test-only tooling. Do not link or ship the Go implementation as a production dependency in SolverNet.

This is a provisional engineering selection, not an assertion that either implementation is fully audited, formally verified, or safe for every untrusted-input context. Before adding dependencies, pin exact versions and commits, inspect transitive dependency licenses and advisories, and test the exact released source.

The two implementations have different proof interfaces and acceptance semantics. The harness must preserve and test those differences instead of flattening them into one assumed contract.

## 2. Candidate A — Rust alloy-trie

Observed release metadata:
- Crate: alloy-trie
- Version: 0.9.9
- Release date shown by docs.rs: 2026-10-27
- Rust edition: 2024
- Minimum Rust version: 1.85
- License: MIT OR Apache-2.0
- Repository: https://github.com/alloy-rs/trie
- Source module: src/proof/verify.rs
- Public API: proof::verify_proof

The verifier accepts a 32-byte root, a Nibbles key, an optional expected value (Some for inclusion, None for exclusion), and an iterator over RLP-encoded proof nodes.

The implementation walks the supplied proof sequence, checks each next node against the expected child reference, decodes trie nodes, handles embedded nodes recursively, and checks the final value or exclusion result. It explicitly rejects incomplete proofs and path growth beyond the 64-nibble key bound.

### Strengths for this prototype

- Native Rust integration and a small, focused trie crate.
- Explicit inclusion and exclusion API.
- Proof nodes are consumed as an ordered path rather than silently treated as an arbitrary key-value bag.
- Source includes tests for empty trie, embedded nodes, inclusion, exclusion, divergent paths, and invalid proof behavior.
- Recent release history shows active maintenance and fixes in exactly relevant parser/proof edge cases.
- MIT/Apache dual licensing is compatible with a permissive public research repository, subject to normal dependency review.

### Version 0.9.9 regression signals

The 0.9.9 changelog records several fixes, and inspection of the merged PR descriptions refines their significance:

- **#180 — verifier panic on malformed in-place extension shape.** An untrusted proof could reach an `unreachable!` branch when an in-place extension contained a non-branch child. The PR notes that with a trusted state root, constructing a matching malformed node requires a Keccak preimage; it is directly reachable when the caller supplies an attacker-controlled root, such as checking a storage proof against an account storage root before authenticating the account proof. The patch converts the panic into a verification error and adds a regression test. This is a direct verifier robustness finding. Our verifier must authenticate the account before using its storage root and must still retain the malformed-shape regression test.
- **#192 — oversized compact leaf/extension path panic.** Compact path decoding could panic when an untrusted key exceeded the 64-nibble bound. The PR notes this could occur through decoding APIs before hash validation, and also after a node matches a caller-provided root. The patch returns a decoding error and tests the exact even/odd boundaries across decoder entry points. This is a direct parser denial-of-service robustness finding.
- **#199 — HashBuilder update-path panic, not a proof-verifier bug.** An inline branch node has no node hash, but update bookkeeping set a hash-mask bit as though it did. The issue affected HashBuilder with update collection enabled and short keys/small values; the PR notes it is rare for 32-byte hashed keys. Keep a regression only if our synthetic fixture generator uses that HashBuilder mode. Do not classify it as a `verify_proof` vulnerability.
- **#182 — serde/hash-builder value-length validation.** Track as a separate builder/serialization regression if the corresponding optional serde path is used; it is not evidence of a flaw in the core proof verifier.

These are concrete upstream correctness/robustness fixes. The first two are particularly relevant to hostile proof input. They do not establish that a CVE was assigned, exploited in production, or that all related issues are closed.

### Important API/semantic constraints

- The key is supplied as nibbles. The caller must derive the correct Ethereum secure-trie key first and convert its bytes to nibbles exactly once.
- The expected value is the raw trie leaf value. Account RLP and storage-value RLP decoding are separate layers above MPT verification.
- The proof iterator order matters. The fixture adapter must preserve the node path order expected by the verifier.
- None represents verified exclusion, not an implicit zero balance. The collateral layer must retain that distinction until the product semantics explicitly approve treating absence as zero.
- The verifier's internal path checks do not establish execution-header authenticity, token code identity, Solidity storage layout, or finality.

## 3. Candidate B — go-ethereum trie.VerifyProof

Observed package documentation and exact tagged source:
- Module: github.com/ethereum/go-ethereum
- Version: v1.17.11 (released 2026-12-03; exact tag source fetched for trie/proof.go)
- Package: trie
- API: VerifyProof(rootHash, key, proofDb)
- License metadata shown by pkg.go.dev: GPL-3.0 and LGPL-3.0
- Repository: https://github.com/ethereum/go-ethereum

The implementation accepts a root hash, raw key bytes, and a key-value proof database. It repeatedly retrieves the node identified by the expected hash, decodes it, follows the key path, and returns either the value or nil for a non-inclusion result.

The generic verifier does not perform the caller's secure-key hashing. For Ethereum account/storage proofs, the harness must pass the already-derived 32-byte secure-trie key:
- account key = keccak256(20-byte address);
- storage key = keccak256(32-byte Solidity storage slot).

The Go implementation is useful as an independent oracle because its proof lookup model differs from Alloy's ordered node iterator.

### Strengths

- Maintained, widely used Ethereum execution client implementation.
- VerifyProof is a dedicated public proof-verification API.
- Its tests include successful proofs, one-element proofs, corrupted proof-node mutation, and non-existent-key proofs.
- The implementation and test suite are part of a major independent execution client rather than a wrapper around Alloy.

### Constraints and risks

- Its proof input is a key-value reader keyed by node hash, not an ordered proof sequence.
- Extra unrelated entries in the proof database are not necessarily rejected by the lookup algorithm. The test harness must explicitly classify this as a policy-level difference rather than assuming the Go API enforces minimal/exact proof consumption.
- Duplicate input nodes can collapse or conflict during map construction; fixture validation must detect duplicate and conflicting nodes before constructing the database.
- It returns nil for non-inclusion. The wrapper must distinguish verified exclusion from missing proof nodes and malformed proof errors.
- The package's reported licensing is GPL/LGPL. Keep it in isolated test-only tooling and conduct a proper license review before distributing any linked binary or derivative. Do not add it to the SolverNet runtime.
- A current package version and active maintenance are not substitutes for a review of advisories, release notes, and the exact pinned source.

## 4. Proof acceptance differences to test

The differential harness must not assume identical proof containers or identical error taxonomies.

| Dimension | alloy-trie 0.9.9 | go-ethereum v1.17.11 |
|---|---|---|
| Input form | Ordered RLP node iterator | Key-value reader indexed by Keccak node hash |
| Key form | Nibbles; caller supplies secure key path | Bytes; caller supplies secure key path |
| Inclusion | Expected raw value as Some | Returns raw value |
| Exclusion | Expected value None | Returns nil value |
| Embedded children | Decodes/processes in-place nodes while walking | Embedded nodes are decoded as part of parent; external hashed children loaded from DB |
| Extra proof material | Ordered stream is checked against expected next node; trailing unrelated node should fail | Unused DB entries may be ignored by lookup |
| Missing node | Verification error | Missing proof node error |
| Error contract | Structured ProofVerificationError | Go error |
| Role | Primary prototype library candidate | Independent differential oracle |

The harness must include:
1. Canonical valid inclusion proof.
2. Canonical valid exclusion proof.
3. Valid path with embedded child.
4. Valid path with hashed child.
5. Missing hashed child.
6. Wrong root.
7. Wrong key.
8. Mutated RLP node.
9. Extra unrelated node appended to Alloy's ordered stream.
10. Extra unrelated node inserted into Geth's proof database.
11. Duplicate identical node in input.
12. Conflicting duplicate hash entry.
13. Truncated proof.
14. A proof with the correct path but wrong expected value.
15. Non-canonical RLP and malformed compact path cases.

Expected divergence:
- A proof database containing valid path nodes plus unrelated unused entries may still verify in Geth because the lookup path never requests those entries.
- The strict fixture/protocol layer must reject unused or duplicate supplied nodes according to the corpus policy.
- This policy must be tested independently from each library's core result. Do not report Geth as incorrect merely because its generic database API has a looser container contract.

## 5. Fixture adapter and normalization boundary

The fixture corpus stores raw proof nodes in the order returned by the proof source, plus the expected secure key and provenance. The adapter may build two separate inputs:
- ordered byte sequence for Alloy;
- hash-indexed in-memory database for Geth.

Normalization is allowed only for transport representation:
- validate even-length hex and byte bounds;
- reject duplicate raw nodes and conflicting node hashes;
- compute Keccak-256 of each raw RLP node for the Geth database key;
- preserve the original raw node bytes;
- do not rewrite RLP, compact paths, child references, or node contents;
- do not silently remove malformed or unrelated nodes from the canonical corpus.

The test harness must retain both the original source order and the hash-indexed map. It must record any conversion loss or collision (which should be impossible for distinct nodes absent a cryptographic collision, but must still be detected as a duplicate-key condition).

For strict proof minimality, implement a small independent path-consumption auditor or use Alloy's ordered verifier as a separate strict-policy check. Do not rely on Geth's database API to reject extra nodes. Do not treat Alloy's acceptance as independent confirmation of Alloy's own parser behavior.

## 6. Security and maintenance review status

Evidence reviewed:
- Alloy 0.9.9 docs and crate metadata.
- Alloy 0.9.9 changelog, including the proof/node fixes listed above.
- Alloy proof verifier source and its in-tree tests.
- go-ethereum trie package documentation for v1.17.11.
- go-ethereum proof.go implementation and proof tests.
- Ethereum execution-spec MPT structural test documentation and recent fixture expansion.

Not established:
- Complete CVE/advisory history for either project.
- Formal verification of either verifier.
- Independent audit coverage of every proof parser branch.
- Whether all current upstream test vectors are imported by both packages.
- Exact dependency graph and license obligations after pinning.
- Fuzz corpus coverage and resource limits under our threat model.
- Equivalence of all malformed-input acceptance behavior.

No claim of “no known vulnerabilities” is made. The review found relevant correctness fixes in Alloy's recent release notes, but did not establish a complete vulnerability history. A separate advisory audit and patch inspection are mandatory before dependency pinning.

## 7. Version pinning plan

Provisional pins for the test spike:
- Rust: alloy-trie = 0.9.9 (exact version, not caret range).
- Go oracle: github.com/ethereum/go-ethereum v1.17.11 (exact module version).

These are proposed pins only. Do not add them until:
1. the relevant Alloy 0.9.9 release tag commit is confirmed;
2. the Go v1.17.11 tag commit is confirmed;
3. release source matches the inspected implementation;
4. transitive dependencies and licenses are inventoried;
5. relevant security advisories are checked;
6. lockfiles and build metadata are committed;
7. the fixture corpus is ready to exercise both.

Do not use a floating latest, branch head, or semver-compatible range for security-critical verification.

## 8. Next implementation sequence

1. Preserve Alloy #180 and #192 as mandatory hostile-input regression tests; preserve #199 only if using the affected HashBuilder update path.
2. Inspect the exact Alloy 0.9.9 release-tag source and patch commits before pinning.
3. Inspect the exact Geth v1.17.11 tag source; the trie/proof.go file has been fetched at that tag.
4. Build a tiny language-neutral corpus schema and hand-checked synthetic vectors before adding code.
5. Implement the Rust adapter around Alloy's verifier without adding custom MPT parsing.
6. Build the Go oracle as a separate test-only executable or CI job, not a production library dependency.
7. Run both against the same canonical proof cases using their native input forms.
8. Add malformed proof mutation and fuzzing before expanding to real EIP-1186 fixtures.
9. Only then decide whether a custom strict proof-container auditor is required beyond Alloy's ordered path verifier.

The first Rust milestone should use upstream verifier logic. We should not write our own MPT decoder merely to reproduce a maintained implementation; custom parsing is justified only by a demonstrated gap and must receive independent review.

## 9. References

- Alloy crate docs: https://docs.rs/alloy-trie/0.9.9/alloy_trie/
- Alloy 0.9.9 changelog: https://docs.rs/crate/alloy-trie/0.9.9/source/CHANGELOG.md
- Alloy source repository: https://github.com/alloy-rs/trie
- go-ethereum trie package: https://pkg.go.dev/github.com/ethereum/go-ethereum/trie
- go-ethereum proof implementation: https://github.com/ethereum/go-ethereum/blob/v1.17.11/trie/proof.go
- go-ethereum proof tests: https://github.com/ethereum/go-ethereum/blob/v1.17.11/trie/proof_test.go
- Ethereum execution-spec MPT tests: https://steel.ethereum.foundation/docs/execution-specs/tests/mpt/

These sources support the implementation and maintenance observations above. They do not constitute an independent security audit.

## 10. Status

Provisional selection: Alloy Rust verifier candidate plus Geth Go differential oracle. No dependency has been added, no fixture corpus has been committed, and no tests or benchmarks have run in SolverNet. The next gate is exact patch/advisory inspection and a language-neutral synthetic corpus.


### Version correction (2026-12-05)

The first draft named go-ethereum v1.17.10. That was stale: v1.17.11 was released on 2026-12-03 and is the current stable release on the review date. The exact v1.17.11 tag version of trie/proof.go was fetched and inspected. The provisional Go oracle pin is corrected to v1.17.11. Do not pin v1.17.10.


## 11. Exact upstream patch and tag provenance

### Alloy v0.9.9

The v0.9.9 annotated tag object resolves to commit:

- Tag: v0.9.9
- Tag object: 7e52df55144c77b2421c07cb356c108f0e02bc4c
- Commit: 407071f900e672ac295a289b05514c7726f485bb
- Tag signature: GitHub tag API reports verified=true, reason=valid
- Release source file inspected: src/proof/verify.rs at v0.9.9, blob  d54ec6babdf29835945987fb6c9d0f298e4bd9bd

Merged patch commits:
- #180: a412b14605645483cd598ded3e2d23a46fdb8887
- #192: ca68ddba019eea12fedbafa45afd54c49ae5153d
- #199: 15bd2475416c60ae5ab3f95cf1f4840c1a6d7544

Patch interpretation:
- #180 is a proof-verifier panic fix. The upstream report says a valid trie cannot have the malformed in-place extension/leaf shape; however, the verifier processes untrusted proof bytes. With an authenticated state root, constructing a matching malformed node requires a Keccak preimage, but the panic is directly reachable if a caller checks storage proof bytes against an attacker-controlled storage root before proving the account that authenticates that root. SolverNet must never perform that ordering.
- #192 is a trie-node decoder panic fix for oversized compact paths. The upstream report explicitly identifies untrusted decoder entry points that can reach the panic before hash checking, plus proof verification when a matching caller-supplied root is used. This remains a mandatory malformed-input regression.
- #199 concerns HashBuilder update collection for inline branch nodes, not verify_proof. It is only relevant if the synthetic fixture generator uses that update path.

### Geth v1.17.11

- Release tag: v1.17.11
- Tag resolves directly to commit: 8f1cb1550562e2066276b9b815af025758e03926
- Exact tagged source file inspected: trie/proof.go
- Tagged source blob: 58075daf9b110b8281674bec9f4895329aeef23a
- Release date: 2026-12-03

The v1.17.11 release is the current stable Geth version on the review date. The package documentation describes VerifyProof as a root/key/proof-database lookup verifier. The function's exact tagged source confirms that it derives the nibble path from the supplied key bytes but does not hash an account address or Solidity storage slot for the caller.

### What this provenance does and does not prove

This establishes which upstream tag and patch metadata informed the provisional selection. It does not establish that every transitive dependency is vulnerability-free, that the upstream projects have completed a full independent audit, or that SolverNet has run these exact versions. The Alloy tag signature verification is an upstream provenance signal, not a substitute for our own lockfile and build evidence.


## 12. Newly identified Geth empty-trie exclusion gap

A review of the current Geth pull-request queue found open PR #36322, “trie: verify absence proofs against the empty root” (opened 2026-12-04; status was open/triage at review time): https://github.com/ethereum/go-ethereum/pull/36322

The PR reports that Geth v1.17.11 VerifyProof returns a missing-root-node error for an absence proof against the empty trie root, even though Trie.Prove emits no proof nodes for an empty trie. The empty trie root is Keccak-256(RLP(empty string)):

    0x56e81f171bcc55a6ff8345e692c0f86e5b48e01b996cadc001622fb5e363b421

The proposed change returns a successful nil value for that root. This is a known correctness gap in the selected Geth oracle version, not a SolverNet assumption.

Consequences:
- Geth v1.17.11 remains useful as an independent oracle for ordinary non-empty inclusion and exclusion proofs.
- It must not be used as the sole oracle for empty-trie exclusion.
- The empty-root case is mandatory in our corpus and must be tested against Alloy and the protocol semantics.
- A Geth failure on this one case is an expected upstream-version limitation until the fix is merged into a tagged release.
- Do not patch or vendor Geth into SolverNet to hide the discrepancy. Either upgrade to a released fix or record this case as an explicit oracle exception.

The corpus now contains a separate synthetic empty-storage-trie exclusion fixture. It is labeled state-exclusion-only and has no expected balance. A verified absence must not be silently converted into a zero collateral balance until the higher-level claim semantics explicitly authorize that interpretation.

This finding demonstrates why the independent oracle is not treated as an unquestionable truth source: it can itself have edge-case gaps.


## 13. Public advisory and dependency-scope check

A bounded public advisory search was performed on 2026-12-05.

- Alloy's repository security page showed zero published security items in the reviewed page snapshot. This is not proof that the crate has no vulnerabilities, private reports, or issues outside GitHub's advisory database.
- Geth's repository advisory page listed published advisories involving ECIES/RLPx peer-key handling and malicious P2P-message denial of service. The reviewed affected ranges were older than the v1.17.11 oracle pin; examples include ECIES fixed in v1.16.9 and P2P message issues fixed in v1.16.8 or earlier.
- No reviewed public advisory specifically identified trie.VerifyProof or MPT proof parsing as the affected component. The open empty-trie exclusion PR #36322 is a correctness gap, not a published security advisory.
- The Geth module's v1.17.11 go.mod has a broad dependency graph and the repository/package licensing metadata includes GPL/LGPL. This reinforces the decision to isolate Geth as a test-only oracle and not link it into SolverNet's production/runtime code.
- Alloy's crate has a focused dependency set in its own Cargo.toml, but its release lockfile includes a much larger dev/test graph. Our prototype must use only the crate's runtime dependency graph and record the resolved Cargo.lock, not inherit upstream dev dependencies.

This was a bounded source review, not a full OSV/GHSA/CVE audit. Before pinning, rerun advisory checks for the exact resolved dependency graph and archive the results with the lockfile. A zero-result search must never be represented as a guarantee of safety.


## 14. Third independent implementation candidate: Parity trie-db

A focused assessment of `ethereum-triedb 0.1.1` and its Parity `trie-db` backend is recorded in `docs/research/MPT-THIRD-ORACLE-REVIEW-0001.md`.

Decision: retain it as a conditional third test-only oracle; do not add or pin it yet.

The crate is a genuinely distinct verification path: it reconstructs a partial trie database from proof nodes and performs a `TrieDB` lookup. Its source is pinned for review to Hyperbridge commit `3e68bda4d40aa1b07467c62b46f1420b27785788`. It depends on an older stack including trie-db 0.28.0, hash-db 0.16.0, memory-db 0.32.0, primitive-types 0.12.0, and rlp 0.5.1.

Important wrapper caveats:
- `StorageProof` stores a `BTreeSet<Vec<u8>>`; duplicate raw nodes are collapsed at construction, so strict duplicate checks must happen first.
- The proof set does not preserve path order and may retain unused nodes; a successful lookup does not establish exact proof consumption.
- The published example proves account inclusion. Non-empty exclusion and empty-root exclusion remain untested in our harness.
- The empty-root behavior must be measured, not inferred from the empty-proof documentation.

The exact Alloy 0.9.9 `verify_proof` source was also rechecked: its empty-trie branch accepts an empty iterator or the canonical RLP empty-string node for the canonical empty root when expected value is `None`, and rejects an inclusion expectation. This is source inspection only; SolverNet has not yet executed the fixture through Alloy.

This assessment does not change the provisional Alloy primary / Geth isolated-oracle selection. The third candidate is worth testing only after the Alloy adapter exists and only if its additional independence justifies its older dependency graph.


## 15. Go-first decision update

The Rust-first selection was reconsidered after implementation-cost discussion. Rust is not required to obtain memory-safety or correctness benefits sufficient to justify introducing a second language for this narrow prototype. Go is the native ecosystem of the Ethereum reference implementation and makes the verifier easier to integrate, fuzz, and maintain alongside Ethereum-specific tooling.

The decision is not to trust Geth blindly. SolverNet will place a strict adapter around the pinned Geth verifier:
- canonical empty-root exclusion is handled explicitly because Geth v1.17.11 has the tracked gap;
- raw proof nodes are hashed into a bounded in-memory reader;
- duplicate and conflicting nodes are rejected before map construction;
- reader lookups are tracked so unused proof nodes are rejected;
- account inclusion is authenticated before the resulting storage root is used;
- all RLP and key derivation steps receive independent vectors and tests.

The Geth module's repository-wide `go.mod` is broad and declares Go 1.25.0. Actual package build closure, dependency footprint, license inventory, vulnerability scan, compile time, and binary size remain measurement gates. If the Geth package is too costly or unsuitable, evaluate a narrowly scoped Go implementation only after specifying it against execution-spec vectors and retaining Geth as differential oracle. Do not revert to Rust by default.

The Alloy 0.9.9 material above remains useful historical research and a possible optional independent oracle. It is not the active primary implementation.
