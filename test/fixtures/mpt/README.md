# MPT fixture corpus

This directory stores language-neutral inputs for ordinary Ethereum MPT verification tests.

## Trust boundary

Every fixture must declare its trust label. The initial corpus uses TEST_FIXTURE_HEADER. A synthetic state root is not an authenticated block header, and a placeholder block hash is not an execution-header proof. Nothing in this directory establishes production finality or operator privacy.

The JSON schema validates transport shape only. It does not prove that a fixture's derivations, RLP, trie roots, code hash, or claimed balance are correct. Those must be checked by the test harness and independent implementations.

## Files

- fixture.schema.json — version 1 fixture transport schema.
- synthetic-single-leaf-token-balance-42-v1.json — synthetic balance-inclusion fixture.
- synthetic-empty-storage-trie-exclusion-v1.json — synthetic state-exclusion-only fixture with an empty storage trie and no balance claim.

## Synthetic fixture provenance

Fixture ID: synthetic-single-leaf-token-balance-42-v1

The fixture was constructed without an RPC provider or live chain data. It contains:
- one account leaf in a synthetic state trie;
- one storage leaf in that account's synthetic storage trie;
- a synthetic token address and account address;
- a synthetic runtime code hash identifier;
- a mapping(address => uint256) declaration at slot 5;
- expected raw balance 42.

The generator used a small independent pure-Python implementation of legacy Ethereum Keccak-256 and minimal RLP encoding. The Keccak implementation passed the published known-answer values for the empty input and ASCII abc. A separate structural RLP self-check decoded the generated account and storage leaf nodes and checked the storage root, code hash, and scalar value against the fixture's derived fields.

These are generator self-checks, not independent MPT implementation checks. The fixture has **not** yet been run through alloy-trie or go-ethereum. Do not describe it as cross-validated.

### Derived values

| Value | Hex |
|---|---|
| Account trie key | 0x3ed02be1e351ddbcc2bf3ffafc25fb42a533df024b33c85f9805e17b60f7230c |
| Solidity mapping slot | 0x9ffaa5f20f00c3a8bc82ecee5745b7637527a09c317629665a988a820a5575ea |
| Storage trie key | 0xc4122fe0103dbf4286bb9a88e0edb7c162617063857a708d8daa49c461600881 |
| Storage root | 0x28aa6e7a554a33ce4807aaa62f6d0256beaf2b27bf889f06e5977f838ed06b3c |
| State root | 0x5aa1bbc7feb367037a6f3809f1b5ab4d5ab60e1516e82dacc6f6909b8f9c7573 |
| Raw balance | 42 |
| Storage scalar RLP | 0x2a |

### Deliberate limitations

- The execution block hash is a placeholder and is not recomputed from a complete execution header.
- The token runtime code hash is a synthetic identifier, not a hash of deployed ERC-20 bytecode.
- The storage layout evidence is synthetic and does not claim a real Solidity compiler layout.
- The balance-inclusion fixture uses a single-leaf account trie and a single-leaf storage trie. It does not exercise branch nodes, extension nodes, embedded child references, hashed child references, exclusion, or non-canonical RLP.
- No production token or chain is represented.

## Corpus growth rules

1. Never overwrite a fixture's meaning. Add a new fixture ID for changed bytes or semantics.
2. Record exact provenance and generator version.
3. Keep positive and negative fixtures separate by expected result and stable rejection category.
4. Preserve raw proof node bytes. Do not normalize RLP or compact paths.
5. Keep synthetic, RPC-derived, and independently reconstructed provenance labels distinct.
6. A real-chain fixture needs a pinned block identity, independently checked header/state root, token runtime code hash, storage-layout evidence, and proof-node source.
7. Quarantine disagreements between independent clients; do not select the result that happens to pass.
8. Do not move a TEST_FIXTURE_HEADER fixture into an authenticated production corpus by editing its label.

## Next gates

- Validate each JSON fixture against the schema.
- Run the same account and storage proofs through Alloy and Geth using their native input forms.
- Independently recompute the three key derivations in a second implementation.
- Add a fixture whose trie path includes an embedded child and one whose path includes a hashed child.
- Add negative mutations with stable expected error classes.


## Empty storage trie exclusion

The second fixture uses the canonical empty-trie root:

    0x56e81f171bcc55a6ff8345e692c0f86e5b48e01b996cadc001622fb5e363b421

It includes an authenticated-by-fixture token account whose storageRoot is the empty trie root, and an empty storage proof array. The expected MPT result is verified exclusion, represented by expectedValue=null and expectedBalance=null.

This is deliberately **not** a zero-balance collateral claim. It only tests the trie-level statement that the queried storage key is absent from an empty storage trie.

Known oracle exception: Geth v1.17.11 currently rejects empty-trie absence proofs with a missing-root-node error; upstream PR #36322 proposes the correction and was open/in triage on 2026-12-05. Alloy's empty-root branch explicitly accepts an empty proof when the expected value is None. This is a required differential case, and the Geth behavior must be recorded as a version-specific gap until a fixed release is available.


## Address roles in the account/storage proof

The account proof authenticates the **token contract account** in the state trie, so its secure key is `keccak256(token.address[20])`. The authenticated account value supplies the token contract's storageRoot and codeHash.

The storage proof authenticates the user's balance mapping entry inside that storage trie. For a conventional `mapping(address => uint256)` at slot 5, its slot preimage is `abi.encode(user.account[20], uint256(5))`; the resulting 32-byte mapping slot is then Keccak-hashed to obtain the secure storage-trie key.

The first Go orchestration draft conflated these two address roles and incorrectly used the user address for the state-trie account proof. The fixtures were correct; the verifier signature and tests have been corrected to accept token contract address and mapping owner as separate inputs. This distinction is now asserted by the Go end-to-end tests.
