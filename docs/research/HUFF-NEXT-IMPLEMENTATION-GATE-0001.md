# Huff Next-Implementation Gate 0001

- Date: 2026-12-05
- Status: Research recommendation partially superseded by candidate implementations; no protocol constants accepted by this document
- Scope: Select the next native Huff contract after CapabilityDigest
- Canonical implementation language: Huff Neo 1.7.1
- Supersedes: Nothing

## 1. Decision summary

Do not implement a stateful capability registry yet.

The existing CapabilityDigest is deliberately stateless. Its candidate schema and the Private Collateral Commitment Profile V1 are still marked proposed. The signer/verifier model, nonce scope, validity-window boundary, delegation semantics, and revocation authority are not settled. A registry written now would silently turn unresolved protocol choices into permanent storage and authorization behavior.

The public-field portion of that recommendation has since been implemented as three separate stateless candidate Huff primitives: `ApplicationDomain`, `OperationHash`, and `ExecutionProfileHash`. They are explicitly candidate implementations and do not accept or freeze the proposed profile. A stateful registry remains premature. The original recommendation to put data and policy commitment derivation on-chain is superseded by the privacy boundary in §3: those openings contain private payloads and blinding factors that must never be supplied in public EVM calldata.

This keeps the sequence composable:

1. `CapabilityDigest`: typed capability identity under EIP-712.
2. Candidate public preimage primitives: canonical application-domain, operation, and execution-profile identifiers. Data and policy commitments remain client-side or inside a private proving environment.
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

Current candidate primitives:

- `ApplicationDomain.huff`: derives the application-domain hash from application ID, namespace version, and chain-trust-profile hash.
- `ExecutionProfileHash.huff`: derives the proposed predicate/output-mode identity.
- `OperationHash.huff`: derives the operation hash from application domain, operation ID, input schema, output schema, and execution profile.

These are separate contracts with separate journals, native tests, and ethers references. They remain candidate implementations, not accepted protocol constants.

**Private commitment boundary:** Do not implement on-chain Huff endpoints that accept the 224-byte claim payload, the policy opening, or either blinding factor. Public calldata is visible; passing those values to an EVM contract would reveal the balance and/or commitment openings. Derive `dataCommitment` and `policyCommitment` client-side or inside a private proving environment, and have a future proof relation establish that the private openings recompute the public commitments. The EVM verifier should receive proof/public inputs, not the private openings.

Candidate non-responsibilities:

- No storage, logs, external calls, delegatecalls, signature verification, issuer admission, nonce consumption, revocation, delegation, time checks, key management, encryption, ZK verification, or evaluator enforcement.
- No production randomness generation or custody.
- No claim that a commitment is encryption or that a commitment proves payload truth.
- No public calldata path for private claim/policy openings.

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
| CMT-008 | No private payload or blinding factor enters public EVM calldata | Source/interface review and calldata visibility analysis |
| CMT-009 | Public preimage primitives match independent ethers and Go/Geth references | Cross-language differential suite |
| CMT-010 | No storage or external-call surface is introduced | Bytecode/source inspection and opcode-level test |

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

The three public-field derivation primitives have been implemented as candidates before profile acceptance, in response to the instruction to continue Huff-first work. This is a deliberate research implementation, not acceptance of the profile. Before treating them as canonical:

1. Review and accept or revise the exact preimages, enum assignments, and semantic rules.
2. Reconcile their interfaces and type strings with the final accepted profile.
3. Add broader native mutation tests for each field and maximum-width values.
4. Preserve independent ethers and Go/Geth vectors.
5. Compile baseline and relaxed-jump variants with pinned Huff Neo.
6. Record creation/runtime bytecode hashes and sizes for all three primitives.
7. Measure execution gas in an explicitly named EVM environment.
8. Perform source/bytecode review separate from the implementation author.
9. Keep all primitives marked candidate until independent security review.

Data and policy openings remain outside public EVM calldata regardless of whether the profile is accepted. No deployment or production-readiness claim follows from passing these tests.

## 11. Chronology and implementation correction

The original recommendation deferred all commitment encoding until profile acceptance. Subsequent work implemented only the public deterministic derivations as separate candidate contracts. This does not freeze protocol constants. A separate privacy review also corrected the original proposal's on-chain data/policy derivation boundary: the claim payload and blinding factors must remain private, so those commitments are to be derived off-chain or inside the proving environment and checked by a future proof relation. The current Huff candidates do not accept private openings.

## 10. Sources within SolverNet

- `docs/decisions/ADR-0006-capability-commitment-schema.md`
- `docs/contracts/capability-digest.md`
- `docs/research/CAPABILITY-DIGEST-HUFF-INTERNAL-REVIEW-0001.md`
- `docs/research/PRIVATE-COLLATERAL-COMMITMENT-PROFILE-V1-DESIGN-0001.md`
- `docs/research/CAPABILITY-ENFORCEMENT-AND-RESOURCE-ECONOMY-0001.md`
- `docs/engineering/HUFF-SOURCE-AND-CONTRACT-JOURNAL-STANDARD-0001.md`

