# Private Collateral Commitment Profile v1 — design proposal

- Date: 2026-12-05
- Status: Proposed implementation profile; not yet accepted as a protocol specification
- Scope: Bind the existing Huff CapabilityDigest fields to one private ERC-20 balance claim and one narrowly scoped predicate policy
- Depends on: ADR-0006, the chain-trust profile, and PRIVATE-COLLATERAL-CLAIM-SCHEMA-V1-DESIGN-0001.md

## 1. Objective and boundaries

This profile defines the first complete commitment composition for one claim:

> At a specified chain and block, does one account's raw balance of one supported ERC-20 meet a minimum threshold?

The first predicate is `balance >= minimumBalance`. The result disclosure mode is Boolean only.

The profile composes:
1. a canonical seven-field collateral payload;
2. a versioned claim-schema identity;
3. an application domain bound to a pinned chain-trust profile;
4. an application-scoped operation identity;
5. a blinded data commitment;
6. a blinded policy commitment;
7. the existing nine-field EIP-712 capability digest.

It does not select a ZK proving system, authenticate a real chain header, prove ERC-20 storage provenance, or implement stateful authorization. Those remain separate gates. In particular, a predicate proof over claimant-supplied balance data is not verified collateral until the state-provenance relation is also proven.

## 2. Canonical claim payload

Use the existing `CollateralBalanceClaimV1` payload:

| Order | Field | Type | Visibility in first proof |
|---:|---|---|---|
| 1 | chainId | uint256 | Public |
| 2 | chainTrustProfileHash | bytes32 | Public |
| 3 | blockNumber | uint64 | Public |
| 4 | blockHash | bytes32 | Public |
| 5 | asset | address | Public |
| 6 | account | address | Public |
| 7 | balance | uint256 | Private |

Canonical bytes are exactly `abi.encode(uint256,bytes32,uint64,bytes32,address,address,uint256)`, 224 bytes, with standard ABI big-endian words, zero-extended uint64/address words, no selector, and no dynamic offsets.

The first pinned synthetic vector is `test/fixtures/collateral/collateral-balance-claim-v1.json`. It is independently checked by ethers 6.17.0, a separate fixed-word JavaScript encoder, and Geth v1.17.11's ABI encoder. It is a serialization test vector, not real-chain evidence.

## 3. Schema identity — simplify to the versioned typed-data type hash

The earlier claim-schema proposal used a second descriptor envelope containing a random schema ID, serialization-profile hash, and semantics hash. For this fixed seven-word record, the recommended v1 simplification is to use the EIP-712-style type hash itself as the schema identity:

```
CollateralBalanceClaimV1(
    uint256 chainId,
    bytes32 chainTrustProfileHash,
    uint64 blockNumber,
    bytes32 blockHash,
    address asset,
    address account,
    uint256 balance
)
```

`claimSchemaHash = keccak256(UTF8(exactTypeString))`

Reasons:
- The type string binds the exact field order, field names, and ABI types.
- The `V1` type name makes the semantic version explicit.
- The ABI static encoding profile is unambiguous and already has an exact 224-byte conformance vector.
- It avoids a second layer of schema IDs and descriptor hashes whose only purpose would be to restate this one fixed schema.

This is a proposal to supersede §4's layered schema descriptor in the earlier claim-schema design. It does not silently change that document's status. Owner acceptance and exact type-hash vectors are still required. Any interpretation or encoding change must use a new type name/version and new vectors; never reinterpret V1.

The schema type hash is a schema identity, not a proof that a supplied payload is valid. The verifier still enforces the normative field constraints from the claim-schema document.

## 4. Application domain

Use the chain-bound application preimage already proposed in the capability preimage review:

```
ApplicationDomain(
    bytes32 applicationId,
    uint32 namespaceVersion,
    bytes32 chainTrustProfileHash
)
```

`applicationDomain = keccak256(abi.encode(APP_DOMAIN_TYPEHASH, applicationId, namespaceVersion, chainTrustProfileHash))`

- `applicationId` is a random opaque bytes32 identifier, assigned once and never recycled.
- `namespaceVersion` is uint32 and starts at 1.
- `chainTrustProfileHash` is the verifier-pinned fork-aware chain trust profile, not a claimant-selected value.
- The consumer independently derives and pins the expected result. It never accepts an arbitrary caller-supplied applicationDomain.

The outer EIP-712 domain already binds chainId and verifyingContract. This applicationDomain adds the fork-aware trust-profile identity without changing CapabilityDigest's ABI.

## 5. Operation identity

Use the application-scoped operation type:

```
Operation(
    bytes32 applicationDomain,
    bytes32 operationId,
    bytes32 inputSchemaHash,
    bytes32 outputSchemaHash,
    bytes32 executionProfileHash
)
```

`operationHash = keccak256(abi.encode(OPERATION_TYPEHASH, applicationDomain, operationId, inputSchemaHash, outputSchemaHash, executionProfileHash))`

For the first operation:
- `inputSchemaHash = claimSchemaHash`.
- `outputSchemaHash` identifies a versioned Boolean result schema.
- `operationId` is an immutable random bytes32 ID, never recycled.
- `executionProfileHash` commits to the declared predicate and disclosure semantics, not to an unselected proof backend and not to proof that an evaluator followed them.

Candidate execution profile type string:

```
CollateralThresholdExecutionV1(
    uint8 predicate,
    uint8 outputMode
)
```

- `predicate = 1`: unsigned `balance >= minimumBalance`.
- `outputMode = 1`: reveal only the Boolean predicate result.

The proof-system identifier/version belongs in a separately versioned proof profile once selected. Do not pretend the current execution profile proves execution or enforces query limits.

## 6. Blinded data commitment

Candidate type string:

```
DataCommitment(
    bytes32 schemaHash,
    bytes32 payloadHash,
    bytes32 blindingFactor
)
```

Derivation:

```
payloadHash = keccak256(canonicalPayloadBytes)

dataCommitment = keccak256(abi.encode(
    DATA_TYPEHASH,
    claimSchemaHash,
    payloadHash,
    dataBlindingFactor
))
```

Requirements:
- `canonicalPayloadBytes` is exactly the 224-byte claim payload.
- The factor is a fresh, uniformly random 32-byte CSPRNG output.
- A new factor is required for every commitment, including repeated identical claims.
- The factor is independent from the policy factor.
- The factor is not public calldata, an event field, telemetry, a log entry, or an ordinary trace field.
- The owner retains the exact payload and factor as opening material.
- Opening recomputes the payload hash and data commitment byte-for-byte.
- The factor is a blinding value, not an encryption key. The commitment does not encrypt or authenticate the payload.

A fixed factor may appear in public test vectors only. Test factors must never be reused in production.

## 6.1 EVM visibility boundary for private commitments

The data and policy commitments are deliberately different from the public application, operation, and execution-profile hashes.

The data commitment depends on a private 224-byte claim payload containing the balance and a fresh secret blinding factor. The policy commitment also depends on a secret independent blinding factor. Passing either opening to a public EVM contract as calldata would expose it to the chain's public execution data and defeat the intended hiding property. A Huff implementation cannot make public calldata private.

Therefore:
- derive dataCommitment and policyCommitment client-side, or inside a private proving environment;
- keep payloads and blinding factors out of public calldata, events, traces, and ordinary telemetry;
- have the eventual ZK relation prove that the private openings recompute the public commitments;
- let an EVM Huff verifier check the proof and public context once a proof system and verifier design are selected.

Do not add an on-chain Huff endpoint that accepts the claim payload or either blinding factor. This is a privacy boundary, not a language preference. Public applicationDomain, operationHash, and executionProfileHash derivations may be implemented on-chain because their preimage fields are intended to be public.

## 7. Narrow policy schema and commitment

The first policy is deliberately limited to the threshold and output mode:

```
CollateralThresholdPolicyV1(
    uint256 minimumBalance,
    uint8 outputMode
)
```

Canonical policy payload:
`abi.encode(uint256 minimumBalance, uint8 outputMode)`, exactly 64 bytes.

Normative v1 rules:
- `minimumBalance` is an unsigned raw token-unit threshold.
- `outputMode = 1` means Boolean-only disclosure.
- Other output modes are invalid in v1.
- The threshold is a public input in the first proof profile. Hiding the threshold is deferred.
- The proof must establish that the public threshold equals the value in the committed policy opening and that outputMode equals 1.

Candidate policy commitment:

```
PolicyCommitment(
    bytes32 policySchemaHash,
    bytes32 policyPayloadHash,
    bytes32 blindingFactor
)
```

```
policyPayloadHash = keccak256(abi.encode(minimumBalance, outputMode))

policyCommitment = keccak256(abi.encode(
    POLICY_TYPEHASH,
    policySchemaHash,
    policyPayloadHash,
    policyBlindingFactor
))
```

Use a fresh independent CSPRNG factor. The factor binds the policy opening without placing it on chain. Since the threshold is public in v1, do not claim that this profile hides the threshold. The factor prevents a public observer from recomputing/linking the policy commitment without the opening and allows the proof to bind the exact committed policy.

This policy does not yet specify a maximum number of evaluations. A proof system cannot stop a caller from requesting repeated proofs. Rate limits, nonce consumption, and adaptive-query controls belong to the later stateful authorization layer. No such enforcement is claimed here.

## 8. Capability composition

The existing `Capability` struct remains unchanged:

```
Capability(
    address issuer,
    address subject,
    bytes32 applicationDomain,
    bytes32 operationHash,
    bytes32 dataCommitment,
    bytes32 policyCommitment,
    uint48 validAfter,
    uint48 expiry,
    uint256 nonce
)
```

The capability issuer signs the EIP-712 digest returned by the existing Huff `CapabilityDigest`.

The consumer must independently enforce:
- expected applicationDomain derived from configured application ID, namespace version, and pinned chainTrustProfileHash;
- expected operationHash for the supported operation;
- expected data and policy commitments;
- subject identity;
- validity-window semantics;
- signature authorization and nonce consumption, once the separate stateful design is accepted.

The digest contract remains unchanged. It hashes opaque commitments and does not derive or authenticate them.

## 9. Required proof relation

The eventual private predicate proof must establish:
1. The private payload is the exact canonical 224-byte V1 claim.
2. Its schema identity is the expected V1 claim schema hash.
3. The payload hash and data commitment recompute with the private data factor.
4. The private balance satisfies `balance >= minimumBalance`.
5. The policy payload is the exact canonical 64-byte V1 policy.
6. The policy schema identity, payload hash, and policy commitment recompute with the independent private policy factor.
7. The public minimumBalance equals the committed policy's minimumBalance.
8. The policy outputMode is exactly 1.
9. Every public context field matches the committed claim and the capability's application/operation context.
10. The proof reveals only the Boolean result and public context.

This is still only the claim-predicate relation. End-to-end collateral verification additionally requires the state-provenance relation: authenticate the block/header under the pinned ChainTrustProfile, prove the token-contract account and storage paths, derive the supported mapping slot, and constrain the authenticated storage scalar to equal the private balance. The proof must combine both relations over the same claim/context. An ordinary verifier that sees the balance is not operator-private.

## 10. Implementation sequence

1. Review and accept or revise this profile and the simplified schema identity.
2. [Implemented] Pin the machine-readable vector for applicationDomain, operationHash, claim schema hash, data commitment, policy schema hash, policy commitment, and final CapabilityDigest.
3. [Implemented] Independently recompute the profile in ethers/JavaScript and Geth/Go; keep encoder implementations separate.
4. [Implemented in part] Verify data/policy openings and reject all seven claim-word mutations, wrong/zero factors, wrong schema hashes, wrong payload lengths, threshold/output-mode changes, and cross-factor reuse. Extend negative coverage to every application/operation/context binding and version boundary.
5. Only after profile acceptance, select a proof backend and implement the private predicate relation.
6. Keep stateful signature/nonce machinery separate until nonce scope, temporal semantics, and signer/verifier model are accepted.

## 11. Non-claims and unresolved choices

- Candidate schema/type hashes are pinned in the synthetic vector, but they are not accepted protocol constants until this profile is reviewed and explicitly accepted.
- No production randomness implementation or secret-opening storage has been selected.
- No proof system, circuit, trusted setup, verifier, or gas budget is selected.
- No state-provenance proof is implemented.
- No stateful authorization, signature verification, nonce consumption, delegation, or revocation is implemented.
- Public threshold disclosure is a deliberate first-profile choice; repeated-query leakage remains a later enforcement problem.
- The policy commitment's blinding factor is for commitment binding/linkability control, not threshold secrecy.


## 12. First complete synthetic commitment vector

A complete candidate vector is committed at `test/fixtures/collateral/collateral-commitment-profile-v1.json`. It includes exact type strings, type hashes, synthetic IDs, both test-only blinding factors, canonical claim and policy payloads, every intermediate commitment, the capability struct hash, and final EIP-712 digest.

| Value | Candidate vector |
|---|---|
| claimSchemaHash | `0xaf3be9e0cd64f959a348352109ba24fb2abafd057c8283c01b9879a664e42bf6` |
| applicationDomain | `0xbf77fa8f14ab708026c3d232a3ba26b49cc9f75d0f9376324afc9829ff73b368` |
| executionProfileHash | `0x195497d72ab530f2771296414b0530fcc32f4cfe9f96312a4a7a4198da2f6dee` |
| operationHash | `0x685341e3b79564b7d311ac42b17ed68aa693bcef62454d70b3b7d1a9080939c6` |
| dataCommitment | `0x1797c9d4907c6425108d04889dbc797d5e23fb6056bd1c1751cdd88488ef7d99` |
| policySchemaHash | `0xae2b4a6c27f2d865e6ee7d85cd5238825c9bb570545d0a196bff25ef48d4e529` |
| policyCommitment | `0x7375df46a55bd10a0b722d19a704d65dcb23128ba57fc5d96d0a491bc065ba75` |
| capabilityDigest | `0x5955b5880fd3877dbf10f5a461ea714601a3098f029536cb708cbef539e1f7e7` |

The test policy uses `minimumBalance = 100000000` raw token units and `outputMode = 1` (Boolean only). The synthetic claim balance is `123456789`, so the test predicate is true. The deterministic test factors are 32 bytes of `0x55` and 32 bytes of `0x66`; they are public test constants and MUST NOT be reused in production.

Independent verification:
- ethers 6.17.0 derives every field and asserts deep equality with the pinned JSON vector in Huff workflow run [47585588679](https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47585588679).
- Geth v1.17.11's ABI encoder and Keccak implementation independently recompute the application domain, execution profile, operation hash, data commitment, policy payload/hash/commitment, capability struct hash, and final EIP-712 digest. The complete Go suite passed in workflow run [47585828884](https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47585828884), source revision `681481126e6997ae0cd84659b04241e514549a89`.
- A native Huff test `PRIVATE_COLLATERAL_PROFILE_BINDS_TO_CAPABILITY_DIGEST` binds the resulting applicationDomain, operationHash, dataCommitment, and policyCommitment into the existing CapabilityDigest. It passes in both baseline and relaxed-jump builds in workflow run [47585909609](https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47585909609), source revision `d4e3f17f16863931fffc52871f363d12ede72187`; the contract's 22 base tests and alternate verifying-contract test also pass.

The opening checkers now also verify valid data/policy openings and reject mutations to each of the seven claim words, data/policy factors (including zero factors), schema hashes, payload lengths, policy threshold, output mode, and cross-factor reuse:
- JavaScript ethers opening checks pass in Huff workflow run [47586893951](https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47586348062).
- Geth-based Go opening checks pass as part of the 41-test suite in run [47586921943](https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47586606150), source revision `baad0babaa5997da8ae844b9b8593dc58a5b5e24`.

These vectors and opening tests are candidate protocol evidence, not owner acceptance of the profile. The fixed factors are test-only. No production CSPRNG/opening store, ZK proof, state provenance, signature verification, or nonce enforcement is included.
