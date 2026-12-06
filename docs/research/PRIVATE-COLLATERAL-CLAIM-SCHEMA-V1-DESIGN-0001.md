# Private collateral claim schema v1 — design proposal

- Status: Research design; not an accepted protocol specification
- Date: 2026-12-05
- Scope: First narrow payload schema for Private Collateral Verification
- Depends on: `CAPABILITY-PREIMAGE-DESIGN-REVIEW-0001.md`
- Implementation status: One synthetic 224-byte canonical payload vector is committed and independently cross-checked in JavaScript and Go; schema identity, data/policy commitment openings, and proofs remain unimplemented

## 1. Decision in brief

The first payload profile should be a single ERC-20 balance claim at one identified Ethereum block and network identity:

`CollateralBalanceClaimV1`

It contains exactly seven fields:

| Order | Field | Solidity ABI type | Meaning |
|---:|---|---|---|
| 1 | `chainId` | `uint256` | EVM chain identifier claimed by the data provider |
| 2 | `chainTrustProfileHash` | `bytes32` | Versioned chain trust-profile hash binding chain identity, fork checkpoint, consensus, and finality rules |
| 3 | `blockNumber` | `uint64` | Block height at which the balance is claimed |
| 4 | `blockHash` | `bytes32` | Claimed block hash; disambiguates the height across forks |
| 5 | `asset` | `address` | ERC-20 contract address |
| 6 | `account` | `address` | Account whose balance is claimed |
| 7 | `balance` | `uint256` | Raw ERC-20 balance in the token's smallest unit |

Canonical payload bytes are exactly:

`abi.encode(uint256,bytes32,uint64,bytes32,address,address,uint256)`

in the field order above: seven 32-byte ABI words, exactly 224 bytes. No selector, dynamic offsets, trailing bytes, strings, decimals, symbols, token metadata, floating-point values, or optional fields are present.

This is a **claim schema**, not a state-proof schema. It is sufficient to develop commitment, opening, and private range-predicate machinery without pretending that the source of the claim is already authenticated. The first proof interface is **balance-private, context-public**: chain trust profile, block, asset, account, threshold, and capability context are public inputs constrained to the committed payload and authorization. They must not be unconstrained private witness fields.

## 2. Why this is the right first slice

The model is intentionally small but not toy-shaped:

- It represents a recognizable financial fact: one account's raw token balance at one block.
- It avoids decimal/display ambiguity by using the token's raw integer units.
- It binds the claim to a chain and a specific block identity.
- It supports a simple private predicate such as `balance >= minimumBalance`.
- It is small enough to encode identically in independent implementations and constrain in a first proof circuit.
- It does not prematurely choose a generalized portfolio language, arbitrary asset list, JSON normalizer, CBOR profile, or proof backend.

The first implementation should not add arrays, multiple assets, native ETH, LP positions, debt, prices, collateral haircuts, or valuation conversions. Each would introduce new semantics and attack surface. Those can be separate schema versions after this profile has independent vectors and a measured proof path. The first provenance support profile is narrower: only explicitly supported, non-proxy, non-rebasing, conventional ERC-20 implementations with independently reviewed storage layouts and pinned runtime code hashes. Assets outside that reviewed profile must fail closed.

## 3. Canonical encoding rules

### 3.1 ABI word rules

Use standard Solidity ABI static encoding, equivalent to `abi.encode`, never `abi.encodePacked`.

- `uint256`: unsigned integer in the range 0 through 2^256−1, represented as one 32-byte big-endian ABI word.
- `uint64`: unsigned integer in the range 0 through 2^64−1, represented as one 32-byte ABI word with the upper 192 bits zero.
- `bytes32`: exactly 32 bytes, unchanged.
- `address`: exactly 20 bytes, represented as one 32-byte ABI word with the upper 96 bits zero.
- Fields appear in the order in the table in §1.
- The encoded payload length MUST equal 224 bytes.
- Decoders MUST reject any other length and MUST reject nonzero high bits in either address word or the uint64 word.
- No decoder may silently truncate, normalize, reorder, or ignore bytes.

The payload is not Solidity function calldata. It has no four-byte selector.

### 3.2 Semantic constraints

A structurally valid encoding additionally requires:

1. `chainId != 0`.
2. `chainTrustProfileHash != bytes32(0)`.
3. `blockNumber` is within uint64 by construction.
4. `blockHash != bytes32(0)`.
5. `asset != address(0)`.
6. `account != address(0)`.
7. `balance` is any uint256 value, including zero and the maximum value.

These checks establish only that the claim is well-formed. They do not establish that the block exists, that the block is canonical/finalized, that the asset is a genuine ERC-20, or that the account's balance mapping contains the claimed value. The chain trust-profile hash must match the verifier's pinned profile, and the block number/hash pair must match an authenticated header; payload values alone establish neither.

No assumption is made about token decimals. A threshold MUST be expressed in the same raw unit as `balance`. Any conversion to human display units is outside the consensus payload and must not affect the predicate.

### 3.3 No implicit normalization

- Addresses are byte values, not case-sensitive strings.
- No ENS resolution or symbol/name lookup is part of the payload.
- No decimal scaling is applied.
- No Unicode or locale behavior exists in this schema.
- No absent/null distinction exists because all seven fields are mandatory.
- Unknown fields are impossible in the fixed-width profile and MUST NOT be appended as extensions.
- Any semantic or encoding change requires a new schema version and a distinct schema identity.

## 4. Schema identity

The schema identity must bind both meaning and encoding. It must not be merely the human-readable string `CollateralBalanceClaimV1`.

The proposed descriptor is:

`CollateralSchema(bytes32 schemaId,uint32 schemaVersion,bytes32 serializationProfileHash,bytes32 semanticsHash)`

where:

- `schemaId` is a fixed, opaque, project-assigned bytes32 identifier for this schema family; it is never recycled.
- `schemaVersion` is exactly 1 for this profile.
- `serializationProfileHash` identifies the seven-field, 224-byte static ABI encoding rules in §3.
- `semanticsHash` identifies the normative field meanings and validity rules in §§1–3.

Candidate derivation:

`schemaHash = keccak256(abi.encode(COLLATERAL_SCHEMA_TYPEHASH, schemaId, uint32(1), serializationProfileHash, semanticsHash))`

The exact constants and canonical preimage bytes are **not frozen in this document**. They must be assigned and published in the vector corpus after the schema text receives independent review. Do not hash an ordinary mutable Markdown rendering and call that a stable protocol constant; define an explicit machine-readable descriptor and pin its exact bytes.

The serialization profile and semantic definition are separate inputs deliberately. Changing ABI encoding while keeping field meanings, or changing field meaning while keeping byte layout, must change the schema identity.

## 5. Commitment construction

For this schema:

`payloadHash = keccak256(canonicalPayloadBytes)`

`dataCommitment = keccak256(abi.encode(DATA_TYPEHASH, schemaHash, payloadHash, dataBlindingFactor))`

Requirements:

- `canonicalPayloadBytes` MUST be exactly the 224-byte encoding defined in §3.
- `dataBlindingFactor` MUST be a fresh, uniformly random 32-byte value from a cryptographically secure random generator.
- A new factor is generated for every commitment, even when the payload repeats.
- The factor MUST NOT be emitted in events, public calldata, logs, telemetry, crash reports, or ordinary application traces.
- The owner retains the factor and exact payload bytes in protected opening material.
- The factor is not a key-encryption key and does not encrypt the payload. It only blinds the hash commitment.
- Loss of the factor prevents the owner from producing the intended opening; compromise of the factor removes the intended hiding against parties who can test candidate payloads.
- A commitment is not a proof that the payload is truthful, valid, or sourced from chain state.

Policy commitments remain separate and MUST use a different independently generated factor and distinct type hash. The policy payload schema is not specified here.

## 6. First private predicate

The first predicate should be deliberately limited to:

`balance >= minimumBalance`

Both values are unsigned integers in raw token units.

The public statement should bind at least:

- the `schemaHash`;
- the `dataCommitment`;
- the `applicationDomain`;
- the `operationHash`;
- the public chain ID, chain trust-profile hash, block number, and block hash;
- the public asset and account;
- the public `minimumBalance` threshold;
- the relevant capability digest or an unambiguous capability identifier;
- the proof-system/profile identifier once one is selected.

The private witness includes the seven decoded claim fields, canonical payload bytes or their constrained equivalent, and the data blinding factor. The first proof's public inputs include chain ID, chain trust-profile hash, block number/hash, asset, account, threshold, schema hash, data commitment, application/operation context, capability identifier, policy commitment/reference, and proof-profile identifier. The proof constrains every public context field to the corresponding committed claim field and authorized capability context. Only balance and the blinding factor are private among the seven claim fields. In the full state-provenance proof, account/storage proof nodes and intermediate decoded values are also private witness material.

The proof relation must establish all of the following, not merely compare two private integers. For end-to-end private collateral verification, it must also incorporate the state-provenance relation described in §7; a separate ordinary verifier that sees the balance is only a local test stage:

1. The witness encodes a structurally valid `CollateralBalanceClaimV1`.
2. The witness's schema identity is the expected v1 schema.
3. The payload hash is computed over the exact canonical 224 bytes.
4. The data commitment recomputes to the public commitment using the secret factor.
5. The predicate `balance >= minimumBalance` holds.
6. The claim's `blockNumber` and `blockHash` equal the authenticated header context; its `asset` and `account` equal the public request context.
7. The claim's `chainId` equals the chain context authenticated by the capability's EIP-712 domain, and `chainTrustProfileHash` equals the verifier-pinned chain trust-profile identity. It is not enough to prove claimant-supplied network identifiers as private witnesses. The expected `applicationDomain` must also be derived from the configured application ID, namespace version, and this same `chainTrustProfileHash`, and the consumer must reject a mismatch. This binds the chain trust-profile identity into the capability struct because CapabilityDigest's current EIP-712 domain contains chain ID and verifying contract but not the trust-profile identity.
8. All public context values are bound into the proof statement so a proof cannot be transplanted to another app, operation, policy, or capability.
9. The threshold is authorized by the committed policy: either the policy opening is checked, or a separate proof establishes that the public threshold is the one committed/authorized. Merely supplying `minimumBalance` as a public proof input does not authorize that threshold.

Whether `minimumBalance` should be public is a deliberate v1 choice: make it public initially. Hiding the threshold as well would add another private input and could leak through repeated adaptive queries. A future output policy must rate-limit or otherwise account for repeated threshold queries; a proof system alone does not prevent inference from many accepted queries.

**Authorization caveat:** the policy payload schema and its commitment-opening/proof relation are not yet defined. Until they are, this is only a predicate proof with an externally supplied threshold, not proof that the capability authorized that threshold. The isolated predicate prototype must label the threshold as an explicit public test parameter. It must not be presented as end-to-end capability enforcement.

This section defines a target relation, not a selected circuit or proof system. No proof-generation or verification implementation is claimed.

## 7. The source-of-truth boundary

This schema does **not** prove actual holdings.

A malicious claimant can encode any balance they choose, compute a valid blinded commitment, and prove that the encoded balance exceeds the public threshold. Every cryptographic step can be correct while the claim is false.

Actual ERC-20 balance verification needs a separate authenticated state-evidence layer. At minimum, that later layer must address:

- a trusted and correctly authenticated block header;
- canonicality/finality and reorganization handling;
- the block's state root;
- the account proof for the token contract's account/storage root;
- the token's balance mapping slot derivation and storage proof;
- correct interpretation of the token's storage layout;
- exceptional or nonstandard token behavior;
- the binding between the proven storage value and this private claim.

A block hash or chain trust-profile hash supplied inside the private claim is just another claimant-supplied field until independently authenticated. A state root supplied by the claimant would be equally untrusted.

### 7.1 ERC-20 storage-layout restriction

The phrase “ERC-20 balance” is an interface-level description, not a universal storage-layout guarantee. The standard does not prescribe one storage slot or one implementation strategy for `balanceOf`. A generic verifier cannot safely infer a token's balance mapping slot from the ERC-20 ABI.

Therefore, the first authenticated-provenance implementation MUST be limited to explicitly supported, non-proxy token implementations whose balance storage layout has been independently established. Proxy, beacon, rebasing, reflection, and externally accounted balance models are unsupported in this first profile. The support record must bind at least:

- chain ID and token contract address;
- token runtime code hash at the proven block;
- the balance mapping slot and exact key-derivation rule;
- a fixed reviewed code/layout profile and the block range over which the assertion is valid;

For a conventional Solidity mapping, the storage location is derived from the account key and the mapping's declared slot using the Solidity storage-layout rules. That formula MUST NOT be assumed for every token merely because it exposes `balanceOf(address)`.

Proxy and beacon support is deferred. If introduced in a later profile, implementation identity and layout must be authenticated at the same block, and unsupported proxy patterns must fail closed.

A token allowlist is not a substitute for proof: it is a bounded support policy that tells the verifier which independently reviewed layout profiles it knows how to verify. Unsupported or ambiguous layouts fail closed. Rebasing, reflection, nonstandard balance semantics, and tokens whose reported `balanceOf` is not represented by the supported storage relation remain unsupported until separately modeled and reviewed.

This restriction belongs to the provenance profile, not to the seven-field claim encoding. The claim schema can represent an address without asserting that SolverNet knows how to authenticate its balance.

The capability's `applicationDomain` must be chain-specific for this profile. Its proposed preimage is `ApplicationDomain(bytes32 applicationId,uint32 namespaceVersion,bytes32 chainTrustProfileHash)`. The chain trust-profile descriptor must itself bind chain ID, genesis hash, a fork-discriminating authenticated checkpoint, consensus/header authentication, and finality policy; the profile hash is pinned by the verifier and versioned when those assumptions change. The consumer pins the expected result for its configured network; a caller-supplied domain is never accepted without comparison. This adds fork-aware trust-profile binding to the already-hashed capability struct without changing CapabilityDigest's nine-field ABI.

The future state-evidence design must select its trust model explicitly: for example, an on-chain light client/finality oracle, a separately governed header attestation, or another independently verifiable source. These choices have materially different security and liveness properties. They are not silently assumed by this schema.

**Privacy requirement:** If the balance must remain hidden from the verifier/operator, the state-provenance relation must be verified inside the privacy-preserving proof (or under a separately documented TEE/threshold trust model). A conventional off-chain verifier that receives the storage proof and decoded value learns the balance. Such a verifier is useful for a local correctness prototype, but it is not operator-private collateral verification. For the ZK path, account/storage proof nodes and decoded storage values should remain private witnesses; the public inputs bind the authenticated state root/header, chain trust profile, token, account, and supported layout profile. The circuit must prove the nested trie paths, canonical RLP decoding, and equality of the authenticated storage value to the private balance. This is a substantial proving workload and is not implemented or estimated yet.

The clean architecture is two relations with an explicit bridge:

- **Claim predicate:** the private committed value satisfies the requested threshold.
- **State provenance:** the value is the authenticated ERC-20 balance for the specified account, asset, chain, and block.

The final accepted result must require both relations, bound to the same claim and context. Passing only the first relation must never be described as verified collateral. The complete flow also requires policy authorization: the threshold and predicate must be authorized by the committed policy. A public threshold supplied only as a proof input is a prototype parameter, not an authorized threshold.

## 8. Rejected scope for v1

| Candidate addition | Reason deferred |
|---|---|
| Token symbol/name/decimals | Mutable or non-authoritative metadata; raw units avoid display ambiguity |
| USD valuation | Requires price source, timestamp, market, decimals, manipulation and staleness rules |
| Multiple assets | Adds arrays, ordering, duplicate handling, and aggregate semantics |
| LP/staked/receipt tokens | Requires protocol-specific position and exchange-rate semantics |
| Debt/liabilities | Requires separate position and valuation models |
| Native ETH | Different account-state proof path from ERC-20 storage |
| Arbitrary JSON/CBOR | No need for a general serializer in this fixed record |
| Hidden threshold | Adds complexity and adaptive-query leakage concerns |
| Source proof inside this payload | Would conflate claimant data with authenticated provenance |

## 9. Required tests before acceptance

The future vector corpus must include, at minimum:

### Encoding and decoding

- Exact 224-byte positive vector.
- Every field's exact 32-byte word and full concatenated preimage.
- Reject 0-, 31-, 191-, 193-, and oversized payload lengths.
- Reject nonzero high bits in the `uint64` word.
- Reject nonzero high 96 bits in each address word independently.
- Reject zero chain ID, zero chain trust-profile hash, zero block hash, zero asset, and zero account.
- Accept zero balance and maximum uint256 balance.
- Verify that field reordering and one-field mutations change the payload hash, including a chain trust-profile hash mutation.
- Same chain ID with a different pinned chain trust-profile hash must not reuse the capability applicationDomain.
- Verify that Ethereum Keccak-256 is used, not FIPS SHA3-256.

### Commitment and opening

- Same payload with two independently generated factors yields distinct commitments.
- Correct factor and payload open successfully.
- One-bit mutation of each payload field fails to open against the original commitment.
- One-bit mutation of the factor fails.
- Wrong schema hash fails.
- Data and policy factors are independently generated; accidental factor reuse is rejected by the client/test harness.
- Repeated payloads do not reuse a factor.
- Opening material is excluded from logs and public outputs in the client integration tests.

### Predicate

- Balance below threshold fails.
- Balance equal to threshold passes.
- Balance above threshold passes.
- Zero threshold and maximum threshold boundary cases.
- Proof statement mutation for every public context field fails verification.
- A proof for one capability/application/operation cannot be replayed under another.

### Provenance negative control

- Construct a perfectly valid commitment and predicate proof over a fabricated balance.
- Demonstrate that the claim predicate alone accepts it.
- Demonstrate that the complete collateral-verification flow rejects it because no valid state-provenance evidence is present.

That negative control is mandatory. It prevents the implementation and documentation from gradually collapsing “private predicate verified” into “collateral verified.”

## 10. Implementation sequence

1. Independent review of this schema and the source-of-truth separation.
2. Freeze the machine-readable schema descriptor, opaque schema ID, serialization profile hash, semantics hash, and exact type strings.
3. Build static cross-language vectors using at least two independent encoders; do not share encoder code.
4. Implement strict decoders and malformed-input tests.
5. Implement commitment/opening code in a mature crypto/runtime library; no custom cryptographic primitive.
6. Implement the predicate relation only after selecting a proving backend based on measured end-to-end suitability.
7. Keep state-provenance research and implementation as a separate workstream.
8. Only then revise ADR-0006 and decide whether this schema is accepted for v1.

## 11. Non-goals and status discipline

This proposal does not provide:
- encryption of collateral data at rest or in transit;
- authenticated provenance of the claimed balance;
- a zero-knowledge proof implementation;
- a selected proving backend;
- a commitment implementation;
- a stateful authorization contract;
- replay protection or nonce consumption;
- a mechanism that forces an evaluator to execute only the authorized predicate;
- output-query privacy or protection against adaptive inference.

The only concrete output at this stage is a proposed canonical seven-field data model and encoding profile. All cryptographic constants, vectors, code, tests, gas measurements, and security claims remain pending.


## 12. First canonical-byte vector (synthetic; not a chain claim)

The first machine-readable encoding vector is committed at:

`test/fixtures/collateral/collateral-balance-claim-v1.json`

It uses the seven fields in §1 with synthetic values:
- chainId: `1`
- chainTrustProfileHash: `0x1111…1111`
- blockNumber: `20000000`
- blockHash: `0x2222…2222`
- asset: `0x3333333333333333333333333333333333333333`
- account: `0x4444444444444444444444444444444444444444`
- balance: `123456789`

The exact 224-byte payload is pinned in the JSON fixture. Its Ethereum Keccak-256 is:

`0x90bfff144041626d2b6831cea229f881b765f6bd1086aebed4d91b13a49658b3`

Independent implementation checks:
- JavaScript ethers 6.17.0 `AbiCoder` encoder.
- A separate fixed-word JavaScript encoder with explicit uint-width and address-padding checks.
- Go-ethereum v1.17.11 `accounts/abi` encoder and `crypto.Keccak256Hash`, in `prototypes/mpt-go/collateral_claim_encoding_test.go`.

The JavaScript and Go checks consume or compare against the same pinned vector. The JavaScript reference passed in Huff workflow run [47584875982](https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47584875982); the Go/Geth reference passed in full MPT workflow run [47584906077](https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47584906077), source commit `ed0d93a8dd2a805b724d098d45660f5324559a78`. The Go test uses Geth's `accounts/abi` and `crypto.Keccak256Hash`; it compares the exact 224 bytes and hash. The vector proves byte-level agreement for this one synthetic example only. It does not freeze the schema descriptor/type hash, prove the semantic schema is final, generate a blinded data commitment, validate an opening, authenticate a block, or prove collateral provenance. No production or real-chain data is present.


## 13. Schema-identity proposal update

The layered descriptor in §4 is retained as historical design context, not silently erased. The newer proposal in `docs/research/PRIVATE-COLLATERAL-COMMITMENT-PROFILE-V1-DESIGN-0001.md` §3 recommends using the versioned EIP-712 type hash of the exact `CollateralBalanceClaimV1(...)` type string as the schema identity. This is simpler for the fixed seven-word v1 record and binds field names, types, and order. The proposal remains pending owner acceptance; do not treat either schema-identity design as accepted until the profile is reviewed.
