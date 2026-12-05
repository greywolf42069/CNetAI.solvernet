# Capability preimage design review 0001

- Status: Design review; recommendation for owner decision, not an accepted protocol specification
- Date: 2026-12-05
- Scope: Resolve serialization and identity questions before implementing commitment encoders

## Executive recommendation

Do not introduce CBOR into the first capability commitment profile.

Use three separate encoding layers:

1. Descriptor envelopes: fixed-width, typed ABI tuples, encoded with standard ABI word rules and hashed with Ethereum Keccak-256.
2. Application data: exact bytes produced by a versioned, schema-specific canonicalization profile. Hash those bytes; do not invent a universal normalizer.
3. Private openings: a fresh, independent 32-byte CSPRNG blinding factor for each data or policy commitment. Keep it outside public calldata and events.

This is the smallest profile that gives independent implementations an exact byte target without committing SolverNet to a general serialization language. Deterministic CBOR remains a valid future option if a concrete descriptor requires nested, heterogeneous data that cannot reasonably be represented as fixed typed fields.

This recommendation does not make a commitment an authorization mechanism, an execution proof, or an output-disclosure control.

## 1. Why fixed ABI tuples win for the current descriptors

The current descriptor candidates are fixed-field records:

- application: application identifier and namespace version;
- operation: operation identifier, input schema hash, output schema hash, execution-profile hash;
- data: schema hash, payload hash, blinding factor;
- policy: policy schema hash, policy payload hash, independent blinding factor.

Every member is fixed-width. There is no need for a general-purpose serializer to encode these records. Standard ABI encoding gives each value a 32-byte ABI word, including zero-extension for narrower unsigned integers and addresses. Exact field order and type strings remain part of the protocol and must be frozen.

Use abi.encode, never abi.encodePacked, for these typed envelopes. Packed encoding is unnecessary and invites ambiguity if a future revision adds dynamic or variable-width members.

### Proposed envelope type strings

These are review candidates, not accepted constants:

- ApplicationDomain(bytes32 applicationId,uint32 namespaceVersion)
- Operation(bytes32 operationId,bytes32 inputSchemaHash,bytes32 outputSchemaHash,bytes32 executionProfileHash)
- DataCommitment(bytes32 schemaHash,bytes32 payloadHash,bytes32 blindingFactor)
- PolicyCommitment(bytes32 policySchemaHash,bytes32 policyPayloadHash,bytes32 blindingFactor)

Each gets its own Ethereum Keccak-256 type hash. Each final commitment is keccak256(abi.encode(TYPEHASH, field1, field2, ...)).

The uint32 namespace version is a deliberate refinement over the earlier bytes32 namespaceVersion candidate: a monotonically increasing integer has one obvious interpretation and avoids pretending a version label is an arbitrary opaque hash. If semantic-version strings or branch identities are required, those belong in human-readable registry metadata, not in the consensus-critical field.

## 2. Application and operation identity lifecycle

### Application identifier

- Assign an opaque 32-byte identifier once, using a cryptographically secure random generator.
- Never derive it from a mutable name, URL, DNS name, deployment address, or display label.
- Never recycle an identifier, including after an application is retired.
- Keep a human-readable registry record mapping the identifier to owner, display name, documentation, status, and supported namespace versions. Registry metadata is discoverability/governance data; the identifier itself remains the cryptographic identity.
- A consumer pins the expected resulting applicationDomain. It must not accept an arbitrary application domain supplied by the capability issuer.

The 32-byte random identifier makes accidental collision negligible; it does not prove who owns the application. Ownership and authorization are separate registry or signature questions.

### Namespace version

- Start at 1; increment when capability semantics change incompatibly.
- Do not mutate the meaning of an already-issued version.
- A security fix that changes what an operation means, what data is interpreted, or what outputs can be released requires a new version or a separately versioned operation/profile commitment.
- A display-only or documentation correction does not require a new cryptographic namespace version.
- Do not permit silent fallback from an unknown version to an older version.

### Operation identifier

- Assign an opaque 32-byte identifier unique within its application namespace; never recycle it.
- Treat the tuple (applicationDomain, operationId) as the human-governed operation identity.
- The operationHash additionally binds input schema, output schema, and execution profile. Changing any of those creates a different operation hash.
- A selector, function name, URL, or model name alone is not an operation identity.
- Registry records should be append-only/versioned. Retired operations remain identifiable but cannot be newly authorized unless policy explicitly permits it.

The application domain is already included in the outer capability struct. It need not be redundantly included in Operation unless a future cross-application registry design demonstrates a concrete benefit.

## 3. Schema identity versus payload serialization

A schema hash and a payload hash answer different questions:

- schemaHash: which exact schema definition governs interpretation?
- payloadHash: which exact byte sequence was supplied under that schema?

The schema descriptor itself should use fixed typed fields where practical: schema identifier, schema version, field identifiers, field types, bounds, nullability, units, and normalization rules. Its hash must commit to all interpretation-relevant semantics. A schema hash over only a display name or URL is insufficient.

The payload hash must be computed over canonical payload bytes defined by that schema's serialization profile. Do not write a universal normalize-arbitrary-JSON function into the protocol. JSON has multiple representational choices and application-level equivalence questions; a generic parser cannot safely decide whether values such as decimal strings, integers, floating-point numbers, absent fields, explicit nulls, Unicode normalization, or duplicate keys are semantically equivalent.

For the first proof-of-concept, choose a deliberately small data model with:
- explicit field order or fixed numeric field identifiers;
- explicit integer widths and signedness;
- explicit byte order;
- explicit string encoding and Unicode policy, or no free-form strings;
- explicit distinction between absent, null, and zero;
- explicit array ordering semantics;
- rejection of duplicate or unknown fields unless the schema explicitly allows extensions;
- bounded lengths and nesting;
- no floating-point values unless a precise representation and equivalence rule are indispensable.

A future schema may select deterministic CBOR, but CBOR by itself is not a canonicalization rule.

## 4. Why CBOR is deferred, not rejected

RFC 8949 defines core deterministic encoding restrictions, but a protocol still has to settle application semantics. Among other things, it must choose preferred serialization, prohibit indefinite-length items, define map-key ordering, decide tag use, specify floating-point behavior, and reject or define duplicate map-key handling. The RFC highlights ambiguity around tags, integer/float equivalence, and duplicate keys.

Those are manageable requirements when a protocol genuinely needs generic structured values. They are unnecessary moving parts for four fixed-width descriptor records.

If CBOR is introduced later, the protocol must:
1. pin RFC 8949 core deterministic encoding requirements, not legacy canonical-CBOR terminology by vague name;
2. define allowed major types, tags, map key types, duplicate-key rejection, and maximum depth/length;
3. define floating-point policy or prohibit floats;
4. define Unicode and text normalization policy at the application layer;
5. publish byte-for-byte vectors and reject non-deterministic encodings;
6. version the serialization profile and never silently reinterpret old commitments.

Reference: RFC 8949 §§4.2, 5.6: https://www.rfc-editor.org/rfc/rfc8949.html

## 5. Blinded data and policy commitments

Candidate construction:

    payloadHash = keccak256(canonicalPayloadBytes)

    dataCommitment = keccak256(abi.encode(
        DATA_TYPEHASH,
        schemaHash,
        payloadHash,
        dataBlindingFactor
    ))

The policy commitment follows the same pattern with its own type hash, policy schema hash, policy payload hash, and independent factor.

Requirements:

- Generate each factor independently from a cryptographically secure random source.
- Require the full 256 bits of factor entropy; do not use timestamps, counters, UUIDs with reduced entropy, user passwords, or deterministic hashes of public metadata.
- Never reuse a factor across commitments, even when the payload is unchanged.
- Keep factors out of chain calldata, events, public logs, analytics, crash reports, and ordinary application telemetry.
- Store factors with the corresponding owner-controlled opening material. Loss means the commitment may become impossible to open; compromise means the hiding property is lost.
- Opening must disclose the exact schema identifier/version, canonical payload bytes, and factor, then recompute the commitment byte-for-byte.
- A ZK proof may use the factor as a private witness, but the circuit must constrain the same hash, schema, operation, application, and policy relations as the public protocol.
- Do not expose payloadHash or policyPayloadHash separately unless the protocol intentionally accepts dictionary-testing risk. They are intermediate values, not public fields.

This is a hash-based hiding construction under the secrecy and unpredictability of the factor, not a Pedersen commitment and not a zero-knowledge proof. It relies on Keccak-256 behaving as a suitable cryptographic hash. It does not conceal metadata such as who submitted a capability, when, or how often.

## 6. Hash agility without downgrade ambiguity

For the initial profile, pin Ethereum Keccak-256. Do not add a caller-selected hash-algorithm field to each commitment.

If a future algorithm migration is required, define a new, explicitly versioned commitment profile with new type strings and conformance vectors. Verifiers must accept only configured profiles; unknown profiles fail closed. Do not try multiple algorithms until one verifies, and do not infer an algorithm from digest shape.

This keeps the current EVM implementation deterministic and avoids turning crypto agility into an algorithm-downgrade surface.

## 7. Consequences for the existing CapabilityDigest

No change to CapabilityDigest.huff is required by this review. It accepts four opaque bytes32 fields and correctly leaves their derivation to upstream protocol components.

The implementation should remain unchanged until:
- the owner accepts the commitment preimage profile;
- exact type strings and type hashes are frozen;
- application/operation lifecycle rules are accepted;
- payload serialization profile for the first PoC is selected;
- opening and factor-handling requirements are represented in client-side tests.

Do not add serialization or blinding logic to the stateless EVM digest contract. It is the wrong trust boundary and would increase calldata/gas without making the evaluator obey the policy.

## 8. Required conformance and adversarial vectors

Before implementation, produce a version-controlled corpus containing:

1. exact type strings, type hashes, ABI words, full preimages, and final Keccak outputs;
2. independent ABI encoders in at least two languages that do not share encoder code;
3. known Ethereum Keccak-256 vectors to catch accidental FIPS SHA3-256 use;
4. zero and maximum values for every bounded integer;
5. wrong application ID, namespace version, operation ID, schema hash, and execution-profile mutations;
6. same payload under two schemas, and same schema with semantically distinct payloads;
7. identical payload with distinct blinding factors producing distinct commitments;
8. one factor reused across data and policy commitments, which must be rejected by the client-side policy/test harness;
9. missing, malformed, short, overlong, duplicate, reordered, and unknown payload fields according to the selected schema profile;
10. opening success and every single-bit/field mutation failure;
11. public-data dictionary demonstration showing that an unblinded low-entropy hash is enumerable, contrasted with a correctly blinded commitment;
12. loss/compromise handling tests for opening material.

The corpus must be treated as protocol test vectors, not generated at test time by the implementation under test.

## 9. Owner decisions requested

| Question | Recommendation |
|---|---|
| Descriptor serialization | Fixed-width typed ABI tuples |
| General CBOR adoption now | No; defer until a concrete schema needs it |
| Application ID | Immutable random bytes32, never recycled |
| Namespace version | uint32, starts at 1, semantic changes are immutable |
| Operation ID | Immutable random bytes32 scoped to application, never recycled |
| Schema identity | Hash of a versioned descriptor containing all interpretation semantics |
| Payload bytes | Exact schema-defined canonical byte profile; no generic JSON normalization |
| Data/policy hiding | Independent CSPRNG 32-byte factors; never publish openings by default |
| Hash algorithm | Ethereum Keccak-256 for profile v1; new profile for migration |
| Stateful authorization | Separate contract and later ADR; not part of this decision |

These are recommendations for explicit owner approval. Until then, ADR-0006 and the preimage proposal remain proposals.
