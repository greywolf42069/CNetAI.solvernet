# Capability commitment preimage design

- Status: Research proposal; no commitment format accepted
- Date: 2026-12-05
- Scope: Canonical derivation of the four opaque bytes32 fields in ADR-0006

## Why this work is next

CapabilityDigest now has a reproducible EIP-712 implementation and independent typed-data vectors. That proves the contract and reference agree on the current ABI/type-hash arithmetic. It does not prove that two independent clients will derive the same `applicationDomain`, `operationHash`, `dataCommitment`, or `policyCommitment` from the same logical object.

Leaving those four fields as unexplained bytes32 values invites encoding drift, ambiguous identity, dictionary attacks against low-entropy inputs, and accidental reuse across applications or schema versions. Stateful signature verification should not be built on top of undefined preimages.

This document proposes a disciplined direction for review. It is not an accepted protocol decision and must not be treated as an implementation specification.

## Design requirements

1. Every commitment has a named, versioned type domain.
2. Encoding is deterministic across languages and implementations.
3. The commitment binds the schema/version used to interpret the committed object.
4. Public identifiers are stable and do not depend on display names, URLs, locale, or JSON key ordering.
5. Low-entropy private data and policy objects must not be exposed to offline dictionary testing by a bare public hash.
6. A verifier can validate the committed object when it is legitimately disclosed, or as a private witness in a proof.
7. No commitment is described as proof that an operation was executed or enforced.
8. Hash algorithms and serialization versions are explicit and crypto-agile without ambiguous downgrade.

## Proposed separation of concerns

| Field | Intended property | Candidate derivation | Privacy posture |
|---|---|---|---|
| `applicationDomain` | Stable application namespace | Deterministic typed hash of opaque application ID, namespace version, and chain trust-profile hash | Public identifier |
| `operationHash` | Stable operation/interface identity | Deterministic typed hash of operation ID and input/output schema hashes plus execution-profile hash | Usually public; must not encode secrets |
| `dataCommitment` | Bind a particular input dataset | Typed hash of schema hash, canonical payload hash, and a fresh 32-byte blinding factor | Blinded; factor remains private until authorized disclosure/proof |
| `policyCommitment` | Bind the exact policy object | Typed hash of policy schema hash, canonical policy hash, and a fresh 32-byte blinding factor | Blinded by default; policy disclosure is a separate decision |

The same bytes32 type does not imply the same derivation. Each field must have a distinct type hash and version.

## Candidate encoding profile

### 1. Fixed-width typed envelopes

For fixed-field descriptors, prefer Solidity/EVM ABI's unambiguous static-word encoding as the canonical preimage:

`keccak256(abi.encode(TYPEHASH, field1, field2, ...))`

Do not use packed encoding for adjacent dynamic or variable-width values. Do not concatenate user-controlled strings without explicit length/domain framing. Implementations in Rust, Go, JavaScript, and other languages must reproduce the exact 32-byte ABI words and Ethereum Keccak-256 padding.

For structured descriptors that cannot be represented as a small fixed tuple, choose one deterministic serialization profile and version it. Deterministic CBOR under RFC 8949 is a candidate; ordinary JSON serialization is not a canonical format unless a separate canonicalization standard and strict data model are selected.

### 2. Application namespace

**Chain-binding correction from design review 0001:** The earlier candidate omitted a globally unique fork-aware chain trust-profile identity. The current candidate includes `chainTrustProfileHash` in the application-domain preimage:

`ApplicationDomain(bytes32 applicationId,uint32 namespaceVersion,bytes32 chainTrustProfileHash)`

The consumer must pin the expected applicationDomain derived for its configured network and reject arbitrary caller-supplied values. CapabilityDigest's existing EIP-712 domain binds chainId and verifyingContract, but not the chain trust-profile hash; putting chain trust-profile identity into the applicationDomain field binds it into the already-hashed capability struct without changing the nine-field digest ABI. This remains a proposal pending acceptance and exact vectors.

Candidate type string:

`ApplicationDomain(bytes32 applicationId,uint32 namespaceVersion,bytes32 chainTrustProfileHash)`

Candidate derivation:

`applicationDomain = keccak256(abi.encode(APP_DOMAIN_TYPEHASH, applicationId, namespaceVersion, chainTrustProfileHash))`

- `applicationId` is an opaque, stable identifier assigned to the application, not a mutable display name or URL.
- `namespaceVersion` identifies the capability namespace's major semantic version.
- Chain ID and verifying-contract address remain in the outer EIP-712 domain; do not duplicate them without a concrete cross-chain requirement.
- An integration must pin its expected `applicationDomain`; accepting any caller-supplied value defeats namespace separation.

Open issue: decide whether environment (production, staging, test) belongs in `applicationId`, `namespaceVersion`, or a separate field. The outer EIP-712 chain domain already separates chains, but it does not distinguish two deployments on the same chain that intentionally share one verifier.

### 3. Operation identity

Candidate type string:

`Operation(bytes32 applicationDomain,bytes32 operationId,bytes32 inputSchemaHash,bytes32 outputSchemaHash,bytes32 executionProfileHash)`

Candidate derivation:

`operationHash = keccak256(abi.encode(OPERATION_TYPEHASH, applicationDomain, operationId, inputSchemaHash, outputSchemaHash, executionProfileHash))`

- `applicationDomain` scopes the operation to the chain-bound application namespace. This is deliberately repeated even though the outer capability also contains it, so operationHash is self-contained in registries, proof statements, and audit records.
- `operationId` is a stable opaque registry identifier. A Solidity selector alone is insufficient: selectors collide and do not capture semantics, schema, or execution constraints.
- `inputSchemaHash` and `outputSchemaHash` commit to versioned schema descriptors.
- `executionProfileHash` commits to the declared execution semantics/constraints, not proof that the evaluator followed them.
- A future registry must additionally require the operation to be registered under the same application namespace.

The schema serialization and registry lifecycle remain open. Do not use a mutable URL as the identity.

### 4. Data commitment and low-entropy privacy

Candidate type string:

`DataCommitment(bytes32 schemaHash,bytes32 payloadHash,bytes32 blindingFactor)`

Candidate derivation:

`dataCommitment = keccak256(abi.encode(DATA_TYPEHASH, schemaHash, payloadHash, blindingFactor))`

- `payloadHash` is the Ethereum Keccak-256 hash of the canonical serialized payload.
- `blindingFactor` is a fresh, uniformly random 32-byte secret generated for each commitment.
- The blinding factor is not included in public capability calldata or public logs.
- The owner retains the factor for later opening; a ZK circuit may use it as a private witness.
- Reusing a factor or publishing it destroys the intended dictionary-resistance property.
- A salt does not protect a compromised endpoint, weak randomness, or a recipient who is legitimately given the opening.

This construction is a hiding commitment only under the assumed secrecy and unpredictability of the blinding factor. It is not a formal zero-knowledge proof and does not itself establish data correctness.

### 5. Policy commitment

Candidate type string:

`PolicyCommitment(bytes32 policySchemaHash,bytes32 policyPayloadHash,bytes32 blindingFactor)`

Candidate derivation:

`policyCommitment = keccak256(abi.encode(POLICY_TYPEHASH, policySchemaHash, policyPayloadHash, blindingFactor))`

Use a fresh independent blinding factor. Do not reuse the data factor. A policy may contain low-entropy choices (thresholds, allowlists, predicates, or business rules) and should not be assumed safe to hash in the clear.

The policy schema must separately define semantics for output limits, repeated queries, adaptive disclosure, expiry, and error behavior. A commitment only binds bytes; it does not enforce the committed policy.

## Critical cryptographic caveats

- Ethereum Keccak-256 is not FIPS SHA3-256. Every implementation must use the Ethereum variant and verify known test vectors.
- A bare hash of low-entropy data is enumerable. Never call an unblinded hash a privacy-preserving commitment.
- A blinding factor must come from a cryptographically secure random source, have sufficient entropy, be unique per commitment, and be stored safely.
- If the factor is lost, the owner may be unable to open the commitment. If it is disclosed too early, dictionary resistance is lost.
- A commitment is binding only under the collision/second-preimage assumptions of the hash and unambiguous encoding.
- A commitment does not prove the payload conforms to its schema; validation or a proof must establish that.
- A proof must bind the commitment, schema, operation, application, policy, and relevant execution context as public inputs.
- Public-chain calldata, events, timing, and access patterns may leak metadata even when the payload itself is hidden.

## Cross-language conformance corpus

Before these derivations are accepted, create one machine-readable vector corpus with:
- exact type strings and type hashes;
- exact ABI preimage bytes;
- expected Keccak-256 outputs;
- valid and invalid schema encodings;
- same logical object encoded by at least two independent implementations;
- mutation vectors for every field;
- wrong type/version/domain vectors;
- zero, maximum, and boundary integer values where applicable;
- blinded payload examples with independently generated factors;
- negative tests proving that unblinded low-entropy examples are enumerable in the test harness, so the privacy warning remains concrete.

The corpus should be consumed by a Huff test harness where relevant and by independent client implementations. Do not let all implementations import one shared encoder and mistake shared code for independent agreement.

## Decisions still required

1. Should deterministic CBOR or fixed ABI tuples be the canonical format for structured schemas?
2. Who assigns and governs `applicationId` and `operationId`, and how are collisions/retirement handled?
3. What is the exact versioning rule for `namespaceVersion`, schema hashes, and execution profiles?
4. Does the data commitment bind raw bytes, a typed logical object, or a normalized domain model?
5. What opening/proof interface receives the blinding factor, and how is accidental publication prevented?
6. Is policy always blinded, or can explicitly public policies use a separate public commitment type?
7. What exact time-window semantics and nonce-consumption scope will the stateful verifier enforce?
8. Is a parent capability identifier required before delegation is designed?

## Recommended next sequence

1. Decide canonical serialization for operation and schema descriptors.
2. Freeze application and operation identity rules.
3. Define the blinded data/policy envelope and key/nonce handling for its randomness.
4. Build cross-language vectors before adding more contract code.
5. Revisit ADR-0006 only after these definitions are concrete.
6. Then design a separate stateful authorization contract; do not overload CapabilityDigest.

## References

- EIP-712: https://eips.ethereum.org/EIPS/eip-712
- Solidity ABI specification: https://docs.soliditylang.org/en/latest/abi-spec.html
- RFC 8949, Concise Binary Object Representation (CBOR): https://www.rfc-editor.org/rfc/rfc8949
- NIST FIPS 202 (SHA-3 family): https://csrc.nist.gov/pubs/fips/202/final

