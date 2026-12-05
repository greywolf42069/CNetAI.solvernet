# MPT state-proof prototype specification 0001

- Status: Implementation specification proposal; not yet independently reviewed
- Date: 2026-12-05
- Scope: Ordinary, balance-revealing Ethereum execution account/storage proof verifier
- Depends on: CHAIN-TRUST-PROFILE-AUDIT-0001.md and PRIVATE-COLLATERAL-ADVERSARIAL-REVIEW-0001.md
- Explicit non-goal: This prototype is not operator-private and does not establish production consensus finality

## 1. Purpose and hard boundary

The first executable milestone is an ordinary verifier for Ethereum execution account and storage proofs against a trusted test fixture's state root. It exists to validate the state-provenance relation before attempting to encode that relation in a zero-knowledge system.

This prototype intentionally receives and decodes the balance. It is balance-revealing test infrastructure. It must not be described as Private Collateral Verification, operator-private verification, a production light client, or proof of finalized mainnet state.

The fixture supplies a trusted execution header identity for testing. It does not prove that the header is canonical or finalized. Production header trust is a separate consensus light-client workstream described in CHAIN-TRUST-PROFILE-AUDIT-0001.md.

## 2. Input model

A fixture case contains:

- fixture identifier and schema version;
- provenance record for the fixture and its expected values;
- execution header fields needed to identify the block and state root;
- token contract address and expected runtime code hash;
- reviewed token layout profile, including balance mapping slot;
- target account address and expected raw balance;
- account proof node byte strings;
- storage proof node byte strings;
- expected outcome and stable rejection category for negative cases.

The JSON fixture representation is a test transport format only. It is not a consensus encoding, commitment preimage, or protocol payload. Do not hash JSON text. Hex byte strings must use lowercase 0x-prefixed even-length hex. Integer values must be decimal strings with no sign, exponent, leading plus, or leading zero except the value zero. Parsers must reject duplicate object keys, unknown mandatory-version fields, malformed hex, and integer overflow.

### 2.1 Fixture field inventory

Required top-level fields:

| Field | Representation | Meaning |
|---|---|---|
| fixtureVersion | decimal string | Fixture schema version |
| fixtureId | ASCII identifier | Stable corpus case name |
| provenance | object | Source and independent-generation record |
| executionHeader | object | Header identity, block number, block hash, state root |
| token | object | Address, runtime code hash, reviewed layout profile |
| account | hex bytes | Target 20-byte address |
| expectedBalance | decimal string | Expected raw uint256 balance |
| accountProof | array of hex byte strings | Ordered RLP-encoded account-trie proof nodes |
| storageProof | array of hex byte strings | Ordered RLP-encoded storage-trie proof nodes |
| expectation | object | Accept/reject and expected error class |

The fixture must contain enough execution-header fields to independently recompute the execution block hash under the selected header encoding/fork rules. If a fixture only provides a claimed block hash and state root, it is suitable for MPT unit tests but not header-hash validation tests. Label those fixture classes separately.

### 2.2 Provenance requirements

Every positive fixture must record:
- originating chain/network and block identifier;
- the exact source client or independently operated sources used to obtain the header and proof;
- how the expected state root and block hash were independently checked;
- how the account and storage proof nodes were obtained;
- token runtime code hash at that block;
- source/compiler/storage-layout evidence for the token's balance mapping slot;
- an independent recomputation of the mapping slot, storage-trie key, and expected balance;
- tool versions and script/source commits used to generate the fixture.

A fixture generated and verified by one implementation is not independent evidence. Prefer two independent clients or one client plus a separately implemented proof generator/verifier. Disagreement quarantines the fixture; do not vote it away or choose whichever result passes.

No real fixture values are invented in this document. The first corpus must be generated from a pinned, reviewed source block and then committed with provenance.

## 3. Exact key derivation

Keep the following values separate and expose them in test diagnostics:

1. Token account trie key:
   - input: exactly 20 address bytes;
   - transform: Keccak-256(address bytes);
   - output: 32-byte state-trie key.

2. Solidity mapping storage slot:
   - input: 32-byte left-padded account address followed by 32-byte big-endian mapping slot index;
   - transform: Keccak-256(concatenation of those 64 bytes);
   - output: 32-byte Solidity storage slot.

3. Storage trie key:
   - input: exactly the 32-byte Solidity storage slot;
   - transform: Keccak-256(storage-slot bytes);
   - output: 32-byte storage-trie key.

These are two distinct Keccak derivations after ABI padding, not one combined hash. Do not use the 20-byte address directly as the mapping preimage. Do not hash the mapping slot twice, truncate it, reverse it, or reinterpret it as a host-endian integer.

For the supported first token profile, the Solidity layout evidence must establish a declaration equivalent to mapping(address => uint256) balances at slot p. This formula is not a universal ERC-20 rule. Unknown layouts, proxies, rebasing/reflection behavior, delegatecall-based accounting, and externalized balances are rejected.

## 4. Trie verification requirements

The verifier must implement the Ethereum Merkle Patricia Trie proof rules, not a simplified Merkle proof.

### 4.1 Node forms

Support and test:
- 17-item branch nodes;
- 2-item extension nodes;
- 2-item leaf nodes;
- hex-prefix compact path decoding, including leaf/extension flags and odd/even path lengths;
- child references represented by embedded RLP when the encoded child is shorter than 32 bytes;
- child references represented by Keccak hash when the encoded child is at least 32 bytes;
- root lookup by the 32-byte root hash.

The proof walker consumes key nibbles in order. It must reject malformed node arity, malformed compact paths, invalid child references, path mismatch, premature termination, and a node whose hash/reference does not match the parent commitment.

A verifier must not assume every child is hash-referenced. Embedded child nodes are valid and must be handled according to the trie rules.

### 4.2 RLP rules

Use strict canonical RLP decoding. Reject:
- non-minimal single-byte/string/list encodings;
- length prefixes with leading zeroes;
- truncated payloads;
- declared lengths that exceed the enclosing input;
- invalid nesting or node arity;
- integer encodings with forbidden leading zero bytes where integer canonicality applies;
- trailing bytes after a complete top-level item.

The account leaf value must decode to the canonical four-field account tuple:
[nonce, balance, storageRoot, codeHash].

The storage leaf value contains the RLP encoding of the storage scalar. Decode that scalar canonically as an unsigned integer. Do not mistake the trie node's byte-string wrapper for the storage scalar itself; test the nested encoding explicitly.

### 4.3 Inclusion and exclusion

The initial collateral path requires inclusion of the token account and target storage slot. The verifier must nevertheless implement and test exclusion semantics because malformed or absent nodes must not be accidentally treated as a zero balance.

A missing account or missing storage slot may semantically correspond to zero under Ethereum state rules, but this prototype's first supported claim profile requires an explicit policy decision before accepting exclusion as a zero-balance proof. Until that decision is made, exclusion is a distinct verified outcome and must not be silently converted to inclusion with value zero.

### 4.4 Proof-node handling

Proof arrays are untrusted. Reject malformed and unrelated nodes under the strict fixture profile. The proof walker must establish that each traversed node is authenticated by the root or a valid embedded parent reference.

The strict corpus may require all supplied nodes to be consumed exactly once, with no duplicates or unused nodes. If compatibility testing shows legitimate provider responses include extra nodes, define a separately versioned provider-normalization layer that strips only cryptographically irrelevant extras before the core verifier. Never weaken the core verifier's path and commitment checks to accommodate provider quirks.

## 5. Verification sequence

Given a trusted fixture header and a claim context:

1. Validate fixture schema and parse all byte strings/integers strictly.
2. Validate execution header fields and recompute the block hash for fixtures that claim header-validation coverage.
3. Require the header's block number/hash to equal the requested claim context.
4. Derive the token account trie key from the exact 20-byte token address.
5. Verify account inclusion against the fixture execution state root.
6. Decode the account tuple canonically; extract storageRoot and codeHash.
7. Require codeHash to equal the pinned reviewed token layout profile's runtime code hash.
8. Derive the Solidity mapping slot from the padded account address and the profile's mapping slot index.
9. Derive the storage trie key by hashing the 32-byte mapping slot.
10. Verify storage inclusion against the authenticated storageRoot.
11. Decode the nested storage scalar canonically.
12. Require the decoded uint256 to equal expectedBalance.
13. Return a structured result identifying the fixture, block, token layout profile, and verified balance.

The result must carry an explicit trust label such as TEST_FIXTURE_HEADER. It must never be convertible to a production-finality result merely by changing a caller-supplied string.

## 6. Stable error taxonomy

The core verifier should expose stable machine-readable categories, including:
- FIXTURE_SCHEMA_INVALID
- HEADER_HASH_MISMATCH
- HEADER_CONTEXT_MISMATCH
- ACCOUNT_KEY_DERIVATION_MISMATCH
- ACCOUNT_PROOF_INVALID
- ACCOUNT_RLP_NONCANONICAL
- ACCOUNT_VALUE_MALFORMED
- TOKEN_CODE_HASH_MISMATCH
- TOKEN_LAYOUT_PROFILE_UNSUPPORTED
- MAPPING_SLOT_DERIVATION_MISMATCH
- STORAGE_KEY_DERIVATION_MISMATCH
- STORAGE_PROOF_INVALID
- STORAGE_RLP_NONCANONICAL
- STORAGE_VALUE_MALFORMED
- BALANCE_MISMATCH
- PROOF_NODES_UNUSED
- PROOF_NODE_DUPLICATE
- PROOF_NODE_MALFORMED

Errors must not include private opening factors or secrets. This prototype is revealing, but diagnostics should still avoid dumping unrelated trie node contents into routine logs.

## 7. Required corpus matrix

Positive cases:
1. Account proof with a short embedded child reference.
2. Account proof with a hashed child reference.
3. Storage proof with an embedded child reference.
4. Storage proof with a hashed child reference.
5. Branch traversal with multiple key nibbles.
6. Extension then leaf traversal.
7. Leaf path with odd nibble count.
8. Leaf path with even nibble count.
9. Zero-valued storage scalar only after zero/exclusion semantics are explicitly approved.
10. Maximum-width uint256 balance.

Negative cases:
1. Wrong state root.
2. Wrong account address/key.
3. Wrong storage root.
4. Wrong storage slot/key.
5. Wrong token contract.
6. Wrong token runtime code hash.
7. Wrong mapping slot profile.
8. Wrong expected balance.
9. Mutated proof node byte.
10. Reordered proof nodes.
11. Truncated proof node.
12. Invalid RLP prefix/length.
13. Non-canonical RLP scalar.
14. Invalid compact-path flag.
15. Wrong odd/even compact-path padding.
16. Branch node with wrong arity.
17. Extension node with empty/invalid child.
18. Leaf path mismatch.
19. Missing child on an inclusion path.
20. Hash reference mismatch.
21. Embedded child whose encoding is not valid under the child-reference rule.
22. Duplicate or unused proof node under strict fixture policy.
23. Non-canonical address padding in fixture metadata.
24. Integer overflow in fixture metadata.
25. Header number/hash mismatch.
26. Header hash recomputation mismatch.
27. A valid proof for a different block with otherwise identical account/storage values.

Every negative case must assert a stable rejection category, not merely a generic failure.

## 8. Differential and mutation testing

Before accepting the ordinary verifier:
- Compare positive and negative fixtures against at least one independent, mature Ethereum client implementation.
- Use a second independent implementation or a separately written reference verifier for the key derivation and RLP/MPT path where practical.
- Mutate every byte of each proof node in turn and require rejection unless the mutation is proven irrelevant to the consumed proof path.
- Mutate state root, storage root, account, mapping slot, storage key, code hash, and expected balance independently.
- Fuzz RLP decoding and trie node parsing with bounded resource limits.
- Set explicit maximum proof-node count, per-node size, total proof bytes, trie depth, and decode recursion. Limits must be justified from real fixtures and hostile-input analysis, not selected only for convenience.
- Test deterministic results across supported architectures and language implementations.
- Record exact source commit, fixture corpus hash, compiler/build identity, test count, and mutation count.

## 9. Benchmark plan

Measure separately:
- fixture parsing;
- RLP decode;
- account trie verification;
- storage trie verification;
- complete ordinary verification;
- peak memory;
- proof bytes and node count;
- worst-case bounded malformed-input cost.

Benchmark at least:
- realistic small proofs;
- proofs with many hashed nodes;
- proofs with embedded children;
- maximum accepted proof sizes;
- adversarial malformed inputs that reach the configured resource limits.

Do not report only median latency. Include p50, p95, p99, maximum observed, and hard resource caps. Separate cold-start from steady-state. The ordinary verifier's performance says nothing conclusive about the eventual ZK circuit cost.

## 10. Privacy and transition to ZK

This prototype receives the balance and proof nodes in plaintext. That is intentional and disqualifies it from operator-private deployment.

The later privacy-preserving relation must reproduce the exact same derivations and acceptance semantics:
- authenticate account trie path against the execution state root;
- parse account RLP canonically;
- authenticate storage trie path against the storage root;
- parse storage scalar canonically;
- enforce code-hash/layout-profile binding;
- equate the authenticated scalar to the committed private balance;
- enforce the threshold and policy relation;
- bind all public context to the capability and chain trust profile.

Do not assume that an ordinary verifier's successful result can be passed to a ZK circuit as an untrusted boolean. If the MPT verifier is outside the circuit, its output must be authenticated under an explicitly specified trust model (for example, a proof-verifying attestation/quorum or TEE), which changes the system's security assumptions.

The first ZK benchmark must cover the complete state relation, not just Keccak or the comparison. Report constraints/gates, prover time, verifier time, memory, proof size, setup/trust assumptions, and the cost of private RLP parsing and variable-length MPT traversal. A fixed-depth/fixed-size circuit may be easier to constrain but must not silently reject valid Ethereum proofs or accept malformed paths.

## 11. Implementation gates

Do not start implementation until:
1. The fixture schema and provenance format are reviewed.
2. At least one positive fixture is generated and independently checked.
3. The token implementation/layout profile is reviewed and pinned.
4. The language and dependency policy are selected with security and reproducibility in mind.
5. The MPT acceptance semantics and resource limits are reviewed.
6. The chain trust profile remains explicitly TEST_FIXTURE_HEADER for this milestone.

Do not start ZK implementation until:
1. The ordinary verifier passes the differential corpus.
2. Mutation and fuzz tests cover the acceptance boundary.
3. The public/private witness partition is frozen.
4. The complete relation has a credible cost estimate.
5. An independent reviewer has challenged the relation and fixture provenance.

## 12. References

- Ethereum.org Merkle Patricia Trie: https://ethereum.org/developers/docs/data-structures-and-encoding/patricia-merkle-trie/
- Solidity storage layout: https://docs.solidity.org/en/latest/internals/layout_in_storage.html
- Ethereum Execution APIs eth_getProof: https://ethereum.github.io/execution-apis/api/methods/eth_getProof/
- EIP-1186: https://eips.ethereum.org/EIPS/eip-1186
- Ethereum RLP reference: https://ethereum.org/developers/docs/data-structures-and-encoding/rlp/

These references describe public protocol behavior and interfaces. The implementation must still be differentially tested and independently reviewed.

## 13. Status

This document specifies the ordinary MPT prototype boundary and the fixture corpus requirements. It does not implement a verifier, provide fixtures, select a language, select a ZK backend, authenticate production headers, or establish operator privacy.


## 14. Initial synthetic corpus artifact

The first positive fixture and transport schema now exist:

- \`test/fixtures/mpt/fixture.schema.json\`
- \`test/fixtures/mpt/synthetic-single-leaf-token-balance-42-v1.json\`
- \`test/fixtures/mpt/README.md\`

The synthetic fixture contains one account-trie leaf and one storage-trie leaf. It is intended to test:
- the three separate key derivations;
- account proof verification against a synthetic state root;
- extraction of storageRoot and codeHash from the authenticated account leaf value;
- storage proof verification against that storageRoot;
- decoding the stored scalar and checking balance 42.

Its generator used a pure-Python legacy Keccak-256 implementation that passed the empty-input and ASCII abc known-answer values, plus a separate structural RLP self-check. These are generator self-checks only. **The fixture has not yet been run through Alloy or Geth and is not cross-validated.**

The fixture's block hash is a placeholder, its token code hash is synthetic, and its layout evidence is synthetic. It is TEST_FIXTURE_HEADER only. It does not exercise branch/extension nodes, embedded children, hashed children, exclusion, or hostile RLP.

The JSON schema intentionally does not impose a proof-node count cap. Runtime byte/node/depth limits must be selected from corpus evidence and hostile-input analysis, not hidden inside a transport schema.



## 15. Empty-trie exclusion semantics and current oracle exception

The corpus now contains:
- a balance-inclusion fixture with a one-leaf storage trie;
- a state-exclusion-only fixture whose authenticated-by-fixture account storageRoot is the canonical empty trie root and whose storage proof array is empty.

The empty trie root is:

    0x56e81f171bcc55a6ff8345e692c0f86e5b48e01b996cadc001622fb5e363b421

For MPT semantics, an empty trie proves exclusion for every key without requiring a node. The verifier result must be an explicit exclusion outcome. It must not be converted into a scalar zero or a balance claim by the MPT layer.

The Geth v1.17.11 oracle currently rejects this case because VerifyProof requests a root node from the proof database even though the empty trie has no nodes. Upstream PR #36322 proposes returning successful nil for the empty root and was open/in triage on 2026-12-05. Record this as a known version-specific Geth gap; do not change expected protocol semantics to match it.

The JSON fixture schema permits an empty proof array and nullable expectedBalance/storageScalarRlp for state-exclusion-only cases. Runtime code must keep the claim mode explicit and reject attempts to treat state-exclusion-only fixtures as balance-inclusion claims.

