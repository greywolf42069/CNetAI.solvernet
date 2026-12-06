# Huff Next-Implementation Gate 0001

- Date: 2026-12-05
- Status: Research recommendation; no protocol constants accepted by this document
- Scope: Select the next native Huff contract after CapabilityDigest
- Canonical implementation language: Huff Neo 1.7.1
- Supersedes: Nothing

## 1. Decision summary

Do not implement a stateful capability registry yet.

The existing CapabilityDigest is deliberately stateless. Its candidate schema and the Private Collateral Commitment Profile V1 are still marked proposed. The signer/verifier model, nonce scope, validity-window boundary, delegation semantics, and revocation authority are not settled. A registry written now would silently turn unresolved protocol choices into permanent storage and authorization behavior.

The recommended next Huff deliverable, after explicit profile acceptance, is a separate stateless `CapabilityCommitmentsV1` contract. It should implement only the fixed-word commitment preimages already specified by the Private Collateral Commitment Profile V1. It must not consume nonces, authorize issuers, verify signatures, manage keys, or claim proof enforcement.

This keeps the sequence composable:

1. `CapabilityDigest`: typed capability identity under EIP-712.
2. `CapabilityCommitmentsV1`: canonical application, operation, data, and policy commitments.
3. A separately designed verifier/admission layer: signer verification and authorization.
4. A separately designed state layer: replay state, expiry, revocation, and delegation.
5. A separately specified proof/evidence layer: correctness and private state provenance.

## 2. Why the stateful registry is not the next contract

A stateful registry would force choices that current records explicitly leave open:

| Decision | Why it changes security behavior | Current state |
|---|---|---|
| Signature/verifier model | Determines what establishes issuer authority; secp256k1 recovery, PQ verification, ZK verification, or trusted verifier adapters have different trust and cost | Open |
| Nonce scope | Determines whether a nonce is unique per issuer, subject, application, verifier, or capability family | Open |
| Nonce allocation | Sequential counters serialize issuance; bitmap windows permit out-of-order use but add scope and storage semantics | Open |
| Time interval | Inclusive expiry and half-open expiry differ at the exact boundary | Open |
| Revocation authority | Determines who can invalidate already-issued capabilities and whether delegation descendants are affected | Open |
| Delegation | Requires parent identity, depth/attenuation rules, and revocation propagation | Open |
| Upgrade/governance | Determines whether policy and verifier behavior can change after capabilities are issued | Open |

A contract that chooses any of these implicitly is not a harmless implementation detail. It changes the authorization protocol.

## 3. Proposed next contract boundary

Candidate name: `CapabilityCommitmentsV1`.

Candidate responsibilities:

- Derive the application-domain hash from the exact fixed tuple in the profile.
- Derive the execution-profile hash for the enumerated collateral predicate/output mode.
- Derive the operation hash from the application domain, operation ID, input schema, output schema, and execution profile.
- Derive the blinded data commitment from the exact 224-byte canonical claim payload and a caller-supplied opening factor.
- Derive the blinded policy commitment from the exact 64-byte canonical policy payload and an independent opening factor.

Candidate non-responsibilities:

- No storage, logs, external calls, delegatecalls, signature verification, issuer admission, nonce consumption, revocation, delegation, time checks, key management, encryption, ZK verification, or evaluator enforcement.
- No production randomness generation. Factors are caller-provided secret opening material; production generation and custody must be designed outside this contract.
- No claim that a commitment is encryption or that a commitment proves payload truth.

The contract should remain separate from `CapabilityDigest`. This avoids expanding the already-reviewed digest ABI and keeps each contract's memory map and invariant set small.

## 4. Candidate entry-point and encoding rules

The exact ABI is intentionally not frozen here. The implementation review must compare two layouts:

- **Typed fixed-argument entry points:** each function receives only static ABI words. This is easiest to inspect in Huff and naturally rejects dynamic offsets.
- **Single profile entry point:** accepts the complete canonical payload and policy tuples in one call. This reduces external calls but increases calldata validation and couples unrelated derivations.

Recommendation: use typed fixed-argument entry points and explicit exact calldata lengths. Reconstruct each canonical ABI preimage in scratch memory and hash the exact byte range. Do not accept arbitrary dynamic bytes in V1.

All integer/address widths must be checked explicitly before hashing. Every enum must reject unknown values. All zero-value rules must come from the accepted profile, not be invented in the Huff implementation. The contract should not silently normalize malformed input.

## 5. Required invariants for the candidate encoder

| ID | Invariant | Required falsification test |
|---|---|---|
| CMT-001 | Only declared selectors are accepted | Unknown selector |
| CMT-002 | Each function accepts one exact calldata length | Truncated and trailing calldata |
| CMT-003 | Address and narrow integer words are canonical | Dirty high bits for every narrow field |
| CMT-004 | Every fixed preimage uses the specified field order | Independent reference vectors |
| CMT-005 | Every field affects the intended commitment | One-field-at-a-time mutation tests |
| CMT-006 | Application domain binds application ID, namespace version, and chain-trust-profile hash | Mutate each field independently |
| CMT-007 | Operation hash binds the application domain and all operation fields | Cross-application and per-field mutation tests |
| CMT-008 | Data commitment hashes exactly the 224-byte claim encoding before the outer commitment | Length, field-order, and per-word mutation tests |
| CMT-009 | Policy commitment hashes exactly the 64-byte policy encoding | Threshold/output-mode mutation tests |
| CMT-010 | Data and policy openings use distinct factors | Cross-factor substitution tests |
| CMT-011 | Zero/invalid factors follow the accepted profile's explicit rule | Zero-factor test |
| CMT-012 | Unknown predicate/output-mode values fail closed | Enum mutation tests |
| CMT-013 | Huff output matches independent ethers and Go/Geth implementations | Cross-language differential suite |
| CMT-014 | No storage or external-call surface is introduced | Bytecode/source inspection and opcode-level test |

The reference implementations must remain independently authored. Sharing one generated preimage helper between Huff, JavaScript, and Go would weaken the differential test.

## 6. Review of the existing candidate profile

The Private Collateral Commitment Profile V1 already supplies candidate type strings, tuple order, fixed payload sizes, and a complete synthetic vector. The current vector is useful for testing, but it does not constitute owner acceptance of the profile.

Before implementation, resolve and record:

1. Whether the simplified `CollateralBalanceClaimV1` type hash is accepted as the schema identity.
2. Whether zero application IDs, operation IDs, schema hashes, chain-trust-profile hashes, and blinding factors are invalid.
3. Whether the execution profile's enum values are permanently fixed for V1.
4. Whether `outputMode = 1` is the only accepted mode in this profile.
5. Whether the contract should validate claim-level semantic constraints or only canonical ABI widths. Prefer keeping claim semantics in the verifier unless a specific invariant must be enforced on-chain.
6. Whether the ABI should expose each derivation separately or expose a single composition method in addition to the individual derivations.

The contract must not infer or authenticate the real-world meaning of a chain-trust-profile hash. It only hashes the supplied, already-pinned value.

## 7. Adversarial review focus

The implementation review should focus on:

- ABI aliasing: short, long, dirty-high-bit, selector-confusion, and overlapping-memory cases.
- Hash-domain confusion: wrong type string, wrong field order, wrong application domain, wrong schema version, and cross-profile substitution.
- Opening mistakes: factor reuse, factor disclosure, zero factor, wrong payload length, and commitment/opening mismatch.
- Integer interpretation: unsigned big-endian words, uint32/uint64 truncation, address padding, and maximum values.
- Cross-language drift: Ethereum Keccak versus FIPS SHA3-256, packed versus standard ABI encoding, and accidental extra padding.
- Memory safety at the EVM level: scratch-region overlap, exact hash lengths, stale-memory dependence, and return-data size.
- Misuse: callers treating a valid commitment as authorization, encryption, proof of ownership, or proof of correct execution.

## 8. Why not combine commitments and digest

Combining all derivations into CapabilityDigest would create one large contract with several distinct schemas and different canonical input shapes. It would also blur the boundary between a capability statement and the data/policy objects it references.

Separate contracts permit:
- independent bytecode and gas measurements;
- smaller review surfaces;
- versioned commitment profiles without changing the capability digest ABI;
- reuse of CapabilityDigest with future data and policy schemas;
- explicit composition tests across contracts.

The cost is an additional call when a consumer composes the primitives. That cost should be measured against the reviewability and reuse benefit rather than assumed to be negligible.

## 9. Implementation gate

Do not begin canonical Huff implementation until the profile owner accepts or revises the exact preimages and semantic rules. After acceptance:

1. Create a dedicated Huff source file and a separate readable contract journal.
2. Add native Huff tests before optimizing the source.
3. Add independent ethers and Go/Geth vectors.
4. Compile baseline and relaxed-jump variants with pinned Huff Neo.
5. Record creation/runtime bytecode hashes and sizes.
6. Measure execution gas in an explicitly named EVM environment.
7. Perform a source/bytecode review separate from the implementation author.
8. Keep the contract marked candidate until independent security review.

No deployment or production-readiness claim follows from passing these tests.

## 10. Sources within SolverNet

- `docs/decisions/ADR-0006-capability-commitment-schema.md`
- `docs/contracts/capability-digest.md`
- `docs/research/CAPABILITY-DIGEST-HUFF-INTERNAL-REVIEW-0001.md`
- `docs/research/PRIVATE-COLLATERAL-COMMITMENT-PROFILE-V1-DESIGN-0001.md`
- `docs/research/CAPABILITY-ENFORCEMENT-AND-RESOURCE-ECONOMY-0001.md`
- `docs/engineering/HUFF-SOURCE-AND-CONTRACT-JOURNAL-STANDARD-0001.md`

