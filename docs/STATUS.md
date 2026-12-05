# Project status

Last updated: 2026-12-05

This file tracks verified state, not aspiration. A proposal is not an implementation, and an implementation is not a security claim.

## Repository baseline

| Item | Status | Evidence |
|---|---|---|
| Repository | Public; foundation documentation and candidate implementation committed | GitHub repository metadata (`private: false`) and commit history |
| Default branch | `main` | GitHub repository metadata |
| Initial charter | Committed | Initial repository commit |
| Source imported from CNetAI.heavy | No | No source migration performed |
| License selected | No | Pending provenance and policy review |

## Workstream gates

| Workstream | State | Exit condition |
|---|---|---|
| Product and threat model | In progress | Assets, adversaries, trust assumptions, leakage, and non-goals reviewed |
| Privacy-preserving networking | Architecture/research baseline committed; implementation not started | Per-traffic-class identities, overlay isolation, host-level egress enforcement, Dandelion adversary evaluation, and packet-level leak tests reviewed |
| Cryptographic standards review | Initial PQC research baseline committed; suite selection not started | ML-KEM, ML-DSA, SLH-DSA, FN-DSA status, AEAD, crypto agility, and EVM verification boundaries evaluated against current standards |
| FHE backend evaluation | Not started | Reproducible benchmark and security/maturity assessment |
| Functional/capability enforcement research | Initial threat/property baseline committed; enforcement model not selected | Workload-specific enforcement matrix, collusion threshold, output leakage controls, and independently reviewed evidence model |
| ERC-8525 standards review | Specification review and first-pass reference-code review committed; full audit not performed | Complete state-machine/backend audit, adversarial tests, authorizer trust review, key-share robustness, and conformance boundaries |
| ZK proof system evaluation | Not started | Soundness, setup, verifier cost, proof size, and circuit constraints measured |
| Threshold model | Not started | Explicit corruption threshold and liveness assumptions |
| EVM interface | CapabilityDigest current nine-field schema compiled/tested under pinned CI at `9ce72699a6a0444f2e2ac50f32887e0b94242cfc`; 20/20 base tests, 1/1 alternate verifying-contract test, both relaxed and baseline builds, and 19 ethers assertions passed | Obtain independent source/bytecode review, benchmark runtime gas, then decide stateful replay/authorization interfaces |
| Resource economy | Initial design hypotheses committed; no market or token design selected | Buyer-funded jobs, workload-specific pricing, verifiable acceptance, provider quality controls, and measured unit economics |
| Decentralized inference | Future candidate workload; research only | Pinned-model pilot with measured cost, latency, validation overhead, and genuine buyer demand |
| Private collateral PoC | Not implemented; claim schema, chain-trust review, adversarial review, and MPT prototype specification committed | Authenticated execution header, independently verified token layout, privacy-preserving state relation, and end-to-end adversarial acceptance tests pass |
| MPT state-proof prototype | Go-first verifier plan committed around Geth v1.17.11 with strict adapter; two synthetic fixtures and Alloy/Parity research retained; no verifier implementation or fixture run yet | Go adapter passes both fixtures and hostile-input tests; exact Go/Geth dependency closure, licenses, fuzz coverage, and resource limits reviewed; optional independent oracle agreement documented |
| Source migration | Blocked pending audit | Component-level provenance, license, secret, and artifact review |
| Production readiness | Not started | Independent security review and explicit release authorization |

## Accepted working decisions

- Huff toolchain research baseline committed in `docs/research/HUFF-TOOLCHAIN-EVALUATION-0001.md`. The project owner selected Huff Neo (hnc) 1.7.1 by ADR-0005, pinned to release commit 2fe1d0c99a6cebd085342ad90415ab09bb71bf7a. This supersedes ADR-0004's legacy TypeScript huffc choice. Hosted Linux installation and current nine-field CapabilityDigest build/test are verified on Ubuntu 24.04 with Huff Neo 1.7.1. Apple Silicon artifact verification remains pending.

- Huff-first EVM implementation policy: canonical contracts are authored in Huff; Solidity is permitted for test/reference/tooling roles only unless an explicit exception is recorded. Each contract receives annotated source and a readable design journal. See `docs/engineering/HUFF-SOURCE-AND-CONTRACT-JOURNAL-STANDARD-0001.md` and `docs/contracts/CONTRACT-JOURNAL-TEMPLATE.md`. This is a policy decision. `contracts/huff/CapabilityDigest.huff` is a candidate primitive that compiles with the pinned compiler, passes 20 base tests plus a separate verifying-contract domain test, matches 19 independent ethers 6.17.0 reference assertions, and has compiler-produced bytecode artifacts. It is not a production authorization contract or security-reviewed release.

- `docs/decisions/ADR-0006-capability-commitment-schema.md` — proposed v1 EIP-712 capability commitment schema and explicit non-claims. The current schema and cross-language vectors pass CI; ADR-0006 remains proposed pending canonical preimage, validity-window, and nonce-scope decisions.
- `docs/decisions/ADR-0001-project-boundaries.md` — project boundaries and cryptographic composition.
- `docs/decisions/ADR-0002-privacy-preserving-networking.md` — layered I2P/Tor networking, Dandelion-style propagation, and no silent direct-TCP downgrade.
- `docs/research/NETWORKING-RESEARCH-0001.md` — protocol guarantees, limitations, identity separation, stream isolation, egress enforcement, and research gates.
- `docs/research/CRYPTOGRAPHY-RESEARCH-0001.md` — PQC standards baseline, crypto agility, signature/KEM choices, AEAD, and EVM verification boundaries.
- `docs/research/CAPABILITY-ENFORCEMENT-AND-RESOURCE-ECONOMY-0001.md` — property separation, ERC-8525 draft review, candidate enforcement compositions, and buyer-funded resource-market hypotheses.
- `docs/research/ERC-8525-SPECIFICATION-REVIEW-0001.md` — specification-level review, release-quorum liveness questions, authorizer trust, evidence boundaries, and adversarial test requirements.
- `docs/research/ERC-8525-REFERENCE-IMPLEMENTATION-REVIEW-0001.md` — source-provenance record and bounded static review of the reference ledger/backend; identifies release-state semantics, 3-of-3 withholding risk, missing partial-decryption proofs, contribution-envelope binding requirements, and targeted adversarial tests.

MPT research artifacts now select a Go-first prototype that reuses Geth v1.17.11's existing Ethereum trie/RLP/Keccak machinery behind a narrow bespoke SolverNet policy adapter. We will not rewrite the trie algorithm or cryptographic primitives. The active plan is `docs/research/MPT-GO-VERIFIER-PLAN-0001.md`. Geth's empty-trie exclusion gap remains tracked in upstream PR #36322 and requires an explicit narrow adapter case. Alloy 0.9.9 is retained as optional independent-oracle research; the Rust adapter plan is superseded, not deleted. Parity `ethereum-triedb` 0.1.1 remains a conditional third-oracle candidate, not pinned or added. Two synthetic fixtures are committed but not yet run through any verifier. These are architecture decisions and research requirements, not implementation evidence or production security claims.
Design rule: **bespoke policy, borrowed cryptographic machinery**. SolverNet owns claim/domain binding, ChainTrustProfile checks, strict input/resource policy, account-first orchestration, privacy/disclosure rules, and typed outcomes; Geth owns the established Ethereum trie and encoding machinery. Any custom trie implementation requires an explicit written exception and independent security review.

## Immediate next actions

1. Build the isolated Go module described in `docs/research/MPT-GO-VERIFIER-PLAN-0001.md`; pin Go toolchain and Geth v1.17.11 exactly.
2. Implement the bounded proof-node reader with duplicate/conflict rejection and consumed-node tracking; add the explicit canonical empty-root exclusion case.
3. Run both committed synthetic fixtures through account-first then storage verification; record exact command, source commit, dependency graph, and output.
4. Validate fixture JSON Schema and add hostile-input tests plus Go fuzz targets for fixture parsing, RLP decoding, proof DB construction, and verifier invocation.
5. Measure actual Geth package dependency closure, compile time, binary size, license inventory, and vulnerability scan before accepting the dependency as long-term.
6. Run Geth differential tests on non-empty inclusion/exclusion. Retain Alloy source/API as an optional independent oracle; no Rust runtime or required Rust CI for the initial milestone.
7. Expand the MPT corpus to embedded-child, hashed-child, branch, extension, non-empty exclusion, malformed-RLP, and mutation cases; define strict unused/duplicate-node policy and hostile-input resource caps.
8. Generate at least one real-chain fixture with independent block/header, token-code-hash, storage-layout, and proof provenance; keep it explicitly separate from synthetic fixtures.
9. Complete independent source and bytecode review of CapabilityDigest; verify stack/memory assumptions and compiler output.
10. Review `docs/research/CAPABILITY-COMMITMENT-PREIMAGE-DESIGN-0001.md` and decide canonical application, operation, data, and policy preimages, including privacy and dictionary-attack analysis.
11. Decide validity-window boundary semantics and nonce ownership/consumption before designing stateful authorization.
12. Benchmark runtime gas under a clearly stated call environment; do not treat native test-runner gas as a deployment benchmark.
13. Accept or revise ADR-0006 before implementing signature verification, nonce consumption, delegation, or revocation state.
14. Pin and verify the Apple Silicon release artifact in a hosted arm64 build job when an appropriate runner is available.
15. Review networking platform constraints, overlay isolation, and host-level egress enforcement.
16. Continue ERC-8525 state-machine/backend review and targeted adversarial tests.
17. Define SolverNet's threshold/corruption model and authenticated contribution envelope before selecting a threshold library.
18. Continue PQC, FHE, ZK, and threshold implementation/library evaluations.
19. Review CNetAI.heavy separately before selecting any code for migration.

## Evidence policy

For every material implementation change, record:
- exact repository commit and changed paths
- compiler/toolchain and dependency versions
- commands and environment used
- test names, counts, and pass/fail results
- adversarial tests and mutation tests
- benchmark methodology and raw outputs
- known limitations and untested assumptions

Do not report a test as passed unless it was run against the stated commit.
