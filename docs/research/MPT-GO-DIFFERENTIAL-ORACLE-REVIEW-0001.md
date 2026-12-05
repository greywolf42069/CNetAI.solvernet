# MPT independent differential oracle review 0001

- Date: 2026-12-05
- Status: Selected test-only oracle; hosted differential checks pass
- Primary implementation: go-ethereum v1.17.11 in Go
- Independent test oracle: @ethereumjs/mpt v10.1.3
- Package license: MPL-2.0
- CI run: https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47580457020
- Source commit: 9a35bfb48737c33ae0ff1d7cdecd562846790665
- Node/npm: 26.14.0 / 11.21.3
- Lockfile: test/reference/mpt-oracle/package-lock.json
- Package source: https://github.com/ethereumjs/ethereumjs-monorepo/tree/%40ethereumjs%2Fmpt%4010.1.3/packages/mpt

## Why this oracle

Use a separate implementation to cross-check proof semantics without adding another production dependency or bringing Rust into the runtime.

EthereumJS MPT v10.1.3:
- implements Ethereum's Modified Merkle-Patricia Trie;
- documents EIP-1186 proof creation and verification;
- exports MerklePatriciaTrie and verifyMPTWithMerkleProof;
- supports both inclusion and exclusion;
- exposes the secure-key hashing option;
- is a test-only npm dev dependency, not imported by the Go module.

The package is published under MPL-2.0 and has five runtime dependencies in its package manifest. The exact package manifest blob reviewed is edf59c1001f0df3c45b5c6b2bf025d651f5cbc2c. The proof implementation blob reviewed is 7c32e35a0e8ae6cd370764edf5017c5a16f4edd1.

## Key semantics

The SolverNet Go adapter already derives secure trie keys:
- token contract account key = keccak256(tokenAddress[20]);
- user mapping entry = keccak256(abi.encode(userAccount,uint256(mappingBaseSlot)));
- secure storage trie key = keccak256(mappingEntry[32]).

The oracle therefore constructs MerklePatriciaTrie with useKeyHashing=false and passes the already-hashed 32-byte key. This prevents a second key hash.

The script verifies:
1. token contract account inclusion against the fixture stateRoot and compares exact account RLP bytes;
2. storage inclusion against the account-authenticated storageRoot and compares exact storage scalar RLP;
3. for the canonical empty-root/empty-proof case, pins EthereumJS v10.1.3's known proof-helper limitation (it throws a missing-node error) and separately checks that the canonical empty trie returns null; the Go adapter owns the narrow spec compatibility case;
4. a non-empty exclusion vector shared with the Go adversarial test, with the trie root independently recomputed using @noble/hashes Keccak;
5. mutated state-root rejection;
6. mutated account proof-node rejection.

The oracle's verification routine checks the expected root when it reconstructs a proof trie. It returns the raw trie value or null for a valid non-existence proof.

## Boundary

- Production verifier remains Go + pinned Geth.
- EthereumJS is only an independent test oracle.
- No production package imports JavaScript, Node, npm, or EthereumJS.
- The oracle does not replace SolverNet's exact-consumption, duplicate-node, resource-bound, typed-error, or empty-root adapter policy. Those are checked by the Go adapter.
- The current differential corpus is the two committed synthetic fixtures, a shared non-empty exclusion vector, and negative controls. The Go and EthereumJS tests now construct the same hashed-branch and embedded-extension node shapes independently. Both RLP encoders are pinned to identical roots: hashed branch `0x535df6b268df8f90be93a34d0fc19315581a29315b4ec2cfa0ab5fe3b95a4b2c`; embedded extension `0x0fc9034c342f6791e5e994a57a9edf1b8cab16abb49efd167d6a66cbdb7b06f5`. The Go tests assert these cross-language root constants. Both fixture scripts and the shared non-empty exclusion vector pass, and npm audit reports zero vulnerabilities for the locked test dependency tree. The empty-root case is a documented adapter exception, not a successful call through EthereumJS's proof helper. Expand the corpus with non-empty exclusion and real-chain proofs plus additional branch/extension/non-canonical cases.
- npm lockfile is generated and committed by CI; npm ci installs the exact resolved tree; npm audit runs at high severity.
- Review the oracle's own dependency graph and license inventory as test tooling; remove it if it creates unacceptable supply-chain or maintenance risk.

## References

- EthereumJS MPT npm package: https://www.npmjs.com/package/@ethereumjs/mpt
- EthereumJS MPT v10.1.3 README/release: https://github.com/ethereumjs/ethereumjs-monorepo/releases/tag/%40ethereumjs%2Fmpt%4010.1.3
- EthereumJS proof implementation: packages/mpt/src/proof/proof.ts at the pinned tag.

## Locked test-oracle dependency tree

The committed npm lockfile resolves:
- `@ethereumjs/mpt` 10.1.3 — MPL-2.0
- `@ethereumjs/rlp` 10.1.3 — MPL-2.0
- `@ethereumjs/util` 10.1.3 — MPL-2.0
- `@noble/curves` 2.4.0 — MIT
- `@noble/hashes` 2.4.0 — MIT (directly pinned for the shared non-empty exclusion vector's Keccak root)
- `debug` 4.4.3 — MIT
- `lru-cache` 11.0.2 — ISC
- `ms` 2.1.3 — MIT

CI uses `npm ci --ignore-scripts`, records the resolved dependency graph, and runs `npm audit --audit-level=high`. The hosted run reported zero vulnerabilities. This is test-only dependency evidence and does not alter the Go production dependency graph.

The cross-language node-shape check passed in hosted CI run 47580457020. EthereumJS independently encoded both structures with `@ethereumjs/rlp` and Keccak-hashed them with `@noble/hashes`; the Go tests independently encoded them with Geth RLP and assert the same two root constants. The hosted npm audit reported zero vulnerabilities.
