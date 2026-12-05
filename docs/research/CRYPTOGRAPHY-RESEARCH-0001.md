# Cryptography Research Note 0001: Post-Quantum Baseline and Algorithm Selection Gates

- Status: Research baseline; no production algorithm suite selected
- Date: 2026-12-05
- Scope: Node identity, capability signatures, key establishment, data encryption, and EVM verification boundaries

## Executive summary

SolverNet should begin from finalized standards, not from a preference for a particular key size or a promising candidate name.

As of this note:
- ML-KEM is standardized in NIST FIPS 203 for key establishment.
- ML-DSA is standardized in NIST FIPS 204 for digital signatures.
- SLH-DSA is standardized in NIST FIPS 205 for stateless hash-based signatures.
- Falcon/FN-DSA remains a candidate to track, but must not be treated as the finalized primary signature standard unless and until the current FIPS 206 status and final text are verified.
- AES-256 remains a strong symmetric baseline when used in a suitable authenticated-encryption construction with sound key management.
- No single algorithm suite solves capability enforcement, FHE, ZK soundness, metadata privacy, endpoint compromise, or EVM verifier cost.

NIST published its post-quantum transition report, IR 8547, in October 2026. It calls for an accelerated, risk-based migration, with high-sensitivity systems prioritized and a broader transition away from quantum-vulnerable public-key cryptography over the 2030–2035 period. NIST also published a December 3, 2026 statement urging organizations to accelerate PQC migration while continuing to evaluate the implications of rapid advances in AI and quantum computing. These are reasons to design crypto agility and PQC support into SolverNet now; they are not evidence that current standardized PQC primitives have been broken.

## 1. Candidate building blocks

### Key establishment

**ML-KEM (FIPS 203)** is the standardized baseline candidate for establishing shared secrets over public channels. It defines ML-KEM-512, ML-KEM-768, and ML-KEM-1024. Parameter selection must be based on the system's target security category, bandwidth, memory, latency, and implementation support—not on a simplistic “bigger is always better” rule.

Research requirements:
- Compare ML-KEM-768 and ML-KEM-1024 under actual node and application workloads.
- Review current FIPS 203 errata and NIST guidance before freezing an implementation.
- Evaluate hybrid classical + PQ key establishment for interoperability and migration, with explicit downgrade resistance and transcript binding.
- Specify KDF, context binding, key confirmation, replay handling, and key lifecycle separately from the KEM.
- Do not describe a KEM as an encryption scheme or as a signature.

### Digital signatures

**ML-DSA (FIPS 204)** is the primary standardized lattice-based signature candidate.

**SLH-DSA (FIPS 205)** is a standardized hash-based signature family that offers a different design basis and may serve as a useful conservative or diversity option where its larger signatures and performance costs are acceptable.

**Falcon / FN-DSA** should remain on the evaluation watchlist because compact signatures may be valuable for bandwidth-sensitive and on-chain-adjacent use cases. However, SolverNet must verify the current FIPS 206 publication status and exact standard before calling it standardized or selecting it as the production baseline. Candidate status is not standard status.

Research requirements:
- Compare ML-DSA, SLH-DSA, and FN-DSA on key sizes, signature sizes, signing/verification latency, memory, side-channel hardening, implementation maturity, audits, and target-platform support.
- Test deterministic/randomized signing requirements and RNG failure behavior exactly as specified by each standard.
- Evaluate public-key and signature encoding canonicalization across Rust, Go, Solidity, and any other implementation language.
- Define signature versioning and key rotation from the start.
- Do not force large PQ signatures into every EVM transaction. Evaluate off-chain verification, succinct proof wrappers, and explicit on-chain verifier cost separately.

### Symmetric encryption

Use a reviewed AEAD construction for application data and transport-independent encrypted objects. AES-256-GCM is a candidate where nonce uniqueness can be robustly guaranteed; misuse-resistant alternatives should be evaluated where nonce management is difficult. The selection must specify nonce construction, per-key usage limits, associated data, key rotation, and failure behavior.

Do not confuse AES-256's symmetric security category with a 256-bit public-key security level.

## 2. Crypto agility and protocol design

The protocol must not hard-code one algorithm into identity, capability, ciphertext, or proof formats.

Every cryptographic object should bind:
- protocol and object version
- algorithm suite identifier
- parameter-set identifier
- key identifier and key epoch
- purpose and role
- canonical encoding
- relevant chain, contract, application, and tenant domains
- expiry and revocation context where applicable

Unknown, deprecated, ambiguous, or disallowed algorithms must fail closed. Algorithm negotiation must be authenticated and transcript-bound. A peer must not be able to force a silent downgrade by stripping supported algorithms.

Agility is not permission to accept arbitrary algorithms. Maintain an explicit allowlist and a migration policy.

## 3. EVM boundary

The EVM cannot be assumed to natively and cheaply verify arbitrary post-quantum signatures or FHE/ZK computations.

Separate:
1. user/node identity authentication
2. capability issuance and authorization
3. off-chain cryptographic execution
4. proof generation
5. on-chain verification and state transition

For each candidate signature or proof system, measure:
- verifier gas
- calldata and storage footprint
- verification latency off-chain
- proof/signature size
- contract code size and upgrade constraints
- denial-of-service cost asymmetry

An off-chain verifier assertion is not equivalent to on-chain verification. If a contract relies on an attestation, document the attestor trust model. If it relies on a proof, specify the exact statement and public inputs the proof binds.

## 4. Implementation rules

- Use maintained, independently reviewed libraries with known provenance.
- Prefer constant-time implementations and documented side-channel posture.
- Verify standards conformance with official test vectors and cross-implementation tests.
- Review errata and security advisories at every dependency update.
- Do not implement lattice schemes, hash-based signatures, AEAD, KDFs, or RNGs from scratch.
- Keep algorithm implementations behind narrow interfaces so they can be replaced without changing capability semantics.
- Include malformed encoding, invalid key, invalid ciphertext, RNG failure, replay, downgrade, and cross-language differential tests.
- Pin dependency versions and record source commit, build provenance, feature flags, and test vectors.

## 5. Open questions

1. Which operations require long-term confidentiality, and for how long?
2. Which identities need PQ signatures: node identity, capability issuer, user, operator, update publisher, or all of them?
3. Do EVM contracts need to verify PQ signatures directly, or can the design use a proof/attestation boundary with explicit assumptions?
4. Which target chains and execution environments matter, and what are their verifier constraints?
5. What hybrid mode is required during migration, and how is downgrade prevented?
6. Which key material must be recoverable, threshold-shared, hardware-backed, or intentionally unrecoverable?
7. How do we rotate keys and algorithms without invalidating still-live capabilities or making historical proofs unverifiable?

## 6. Sources

- NIST FIPS 203 (ML-KEM): https://csrc.nist.gov/pubs/fips/203/final
- NIST FIPS 204 (ML-DSA): https://csrc.nist.gov/pubs/fips/204/final
- NIST FIPS 205 (SLH-DSA): https://csrc.nist.gov/pubs/fips/205/final
- NIST IR 8547 (October 2026): https://csrc.nist.gov/pubs/ir/8547/final
- NIST PQC project and standardization status: https://csrc.nist.gov/Projects/Post-Quantum-Cryptography
- NIST statement on implications of recent cryptographic security research (December 3, 2026): https://www.nist.gov/pqc/nist-statement-implications-recent-research-cryptographic-security

## 7. Status

This note establishes candidates and evaluation gates only. It does not select a final algorithm suite, certify any implementation, or establish post-quantum security for SolverNet as a whole.
