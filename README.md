# CNetAI.solvernet

**SolverNet** is the research and development home for CNET's cryptographic capability infrastructure: narrowly authorized, verifiable operations over protected data, with native EVM integration.

The goal is not to build another generic blockchain. The goal is to make cryptographic authorization and verifiable computation usable by smart contracts and applications without giving operators unrestricted access to sensitive inputs.

## Current status

This is a **public development repository**. It is developed independently from [CNetAI.heavy](https://github.com/greywolf42069/CNetAI.heavy); no source-code migration from that private repository has been performed.

- Product direction and threat model: under active architecture review.
- Cryptographic primitives: standards and library research committed; suite/backend selections remain open.
- EVM primitive: native Huff Neo `CapabilityDigest` candidate; 21/21 native tests, alternate verifying-contract test, baseline/relaxed builds, and 20 independent ethers reference assertions pass in hosted CI. Internal source review is recorded; independent security review remains outstanding. It is not an authorization contract.
- Flagship proof of concept: Private Collateral Verification remains unimplemented. The proposed v1 claim/commitment profile now has synthetic cross-language vectors and opening-mutation checks, but no ZK proof, authenticated state provenance, production randomness/opening store, or authorization state machine.
- MPT research: a Go adapter around pinned Geth v1.17.11 and an independent test-only EthereumJS MPT oracle are implemented. Synthetic inclusion/exclusion and selected node-shape vectors pass hosted CI; no authenticated real-chain proof, header/finality verifier, or privacy-preserving proof is implemented.
- Security review: no independent project-wide security audit completed.

Nothing in this repository should be interpreted as production-ready cryptography.

## Initial research direction

The current design hypothesis combines:

- Post-quantum key establishment and signatures, selected against current standards and implementation maturity.
- Symmetric authenticated encryption for data at rest and in transit.
- Fully homomorphic encryption (FHE) for selected computations over ciphertext.
- Zero-knowledge proofs (ZK) for independently verifiable statements.
- Threshold cryptography where distributed trust is required.
- EVM contracts and developer tooling for capability authorization and result verification.

These components solve different problems. They are not interchangeable, and no claim of cryptographic enforcement will be made unless the selected construction actually enforces it.

## Core design principle

A capability should authorize a specific subject to perform a specific operation over specifically committed data, under explicit context and disclosure constraints. It must not silently become general permission to decrypt or inspect the underlying data.

The proposed capability model will investigate:

- issuer and subject
- permitted function or computation
- data and policy commitments
- chain and contract domain separation
- expiry, nonce, and replay protection
- delegation and revocation semantics
- permitted output and disclosure policy

The exact enforcement mechanism remains an open research question. A signed policy object alone does not enforce restrictions on a malicious evaluator.

## EVM implementation policy

SolverNet is Huff-first for canonical EVM contracts. Huff source will be heavily but selectively commented: stack contracts, memory and calldata layouts, storage effects, branch conditions, external-call assumptions, and security invariants must be understandable to a reviewer. Solidity may be used for test harnesses, differential reference models, and tooling, but is not the canonical contract language unless an explicit decision records an exception.

Every contract will have a readable companion journal under `docs/contracts/`. It will preserve the design story, adversarial inspiration, threat model, alternatives, security invariants, testing history, open questions, and source/build provenance. Dense stack maps and opcode details belong in appendices so the narrative remains readable. See `docs/engineering/HUFF-SOURCE-AND-CONTRACT-JOURNAL-STANDARD-0001.md`.

## Development rules

1. Preserve the original repository. No broad copy, rewrite, or destructive operation against CNetAI.heavy.
2. Work in small, reviewable changes with explicit scope.
3. Record source commit, toolchain, build inputs, and test evidence for migrated components.
4. Prefer established, audited cryptographic implementations over novel primitive implementations.
5. Do not invent cryptography or claim post-quantum security based on key size alone.
6. Fail closed on invalid capabilities, domain mismatches, expired grants, replay, and unverifiable results.
7. Keep experimental code clearly separated from production-intended code.
8. No production deployment or irreversible cutover without explicit authorization.

## First proof of concept

**Private Collateral Verification**

A user supplies encrypted collateral data. A narrowly scoped authorization permits a defined predicate to be evaluated. The system returns a result and proof that an EVM contract can independently verify before acting.

The proof of concept must explicitly test:
- whether the evaluator can recover plaintext
- whether an unauthorized function can be evaluated
- whether inputs, outputs, or metadata leak beyond the declared policy
- replay, expiry, revocation, and cross-contract/domain attacks
- correctness against a plaintext reference implementation
- gas, latency, memory, and ciphertext-size costs

## Repository map

The repository structure grows with reviewed implementation needs.

- `docs/STATUS.md` — verified project state and current gates
- `docs/decisions/` — architecture decision records
- `docs/research/` — standards, primitive, and library evaluations
- `docs/security/` — threat model and security requirements
- `docs/engineering/` — implementation and documentation standards
- `docs/contracts/` — per-contract design journals
- `test/fixtures/mpt/` — versioned, provenance-labeled MPT test fixtures (synthetic fixtures are not production header evidence)

## Licensing

No license has been selected yet. Do not assume this repository is open source or copy third-party code into it until provenance, licensing, and dependency obligations have been reviewed.

## Contributions

Architecture and security changes should arrive with a stated threat model, alternatives considered, tests, and evidence. Experimental results must be labeled as such.
