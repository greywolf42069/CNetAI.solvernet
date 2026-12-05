# Project status

Last updated: 2026-12-05

This file tracks verified state, not aspiration. A proposal is not an implementation, and an implementation is not a security claim.

## Repository baseline

| Item | Status | Evidence |
|---|---|---|
| Repository | Private; foundation documentation committed | GitHub repository metadata and commit history |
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
| EVM interface | Not implemented | Versioned interface, domain separation, replay rules, and tests |
| Resource economy | Initial design hypotheses committed; no market or token design selected | Buyer-funded jobs, workload-specific pricing, verifiable acceptance, provider quality controls, and measured unit economics |
| Decentralized inference | Future candidate workload; research only | Pinned-model pilot with measured cost, latency, validation overhead, and genuine buyer demand |
| Private collateral PoC | Not implemented | End-to-end adversarial acceptance tests pass |
| Source migration | Blocked pending audit | Component-level provenance, license, secret, and artifact review |
| Production readiness | Not started | Independent security review and explicit release authorization |

## Accepted working decisions

- Huff toolchain research baseline committed in `docs/research/HUFF-TOOLCHAIN-EVALUATION-0001.md`. The project owner selected the original `huffc@0.0.25` compiler by ADR-0004. Its upstream repository is archived and package metadata declares LGPL-3.0; maintenance, dependency, and EVM-target risks are accepted for now and must be mitigated through pinning, regression fixtures, disassembly, and reproducible builds. Huff Neo was evaluated as an alternative but is not selected. Compiler installation, tests, bytecode comparison, and Apple Silicon compatibility remain unverified.

- Huff-first EVM implementation policy: canonical contracts are authored in Huff; Solidity is permitted for test/reference/tooling roles only unless an explicit exception is recorded. Each contract receives annotated source and a readable design journal. See `docs/engineering/HUFF-SOURCE-AND-CONTRACT-JOURNAL-STANDARD-0001.md` and `docs/contracts/CONTRACT-JOURNAL-TEMPLATE.md`. This is a policy decision; no Huff contract or compiler toolchain has been implemented or selected yet.

- `docs/decisions/ADR-0001-project-boundaries.md` — project boundaries and cryptographic composition.
- `docs/decisions/ADR-0002-privacy-preserving-networking.md` — layered I2P/Tor networking, Dandelion-style propagation, and no silent direct-TCP downgrade.
- `docs/research/NETWORKING-RESEARCH-0001.md` — protocol guarantees, limitations, identity separation, stream isolation, egress enforcement, and research gates.
- `docs/research/CRYPTOGRAPHY-RESEARCH-0001.md` — PQC standards baseline, crypto agility, signature/KEM choices, AEAD, and EVM verification boundaries.
- `docs/research/CAPABILITY-ENFORCEMENT-AND-RESOURCE-ECONOMY-0001.md` — property separation, ERC-8525 draft review, candidate enforcement compositions, and buyer-funded resource-market hypotheses.
- `docs/research/ERC-8525-SPECIFICATION-REVIEW-0001.md` — specification-level review, release-quorum liveness questions, authorizer trust, evidence boundaries, and adversarial test requirements.
- `docs/research/ERC-8525-REFERENCE-IMPLEMENTATION-REVIEW-0001.md` — source-provenance record and bounded static review of the reference ledger/backend; identifies release-state semantics, 3-of-3 withholding risk, missing partial-decryption proofs, contribution-envelope binding requirements, and targeted adversarial tests.

These are architecture decisions and research requirements, not implementation evidence or production security claims.

## Immediate next actions

1. Review the networking research note and select supported operating systems and packaging constraints.
2. Specify per-traffic-class identities, overlay isolation, and host-level egress enforcement before coding.
3. Build a packet-capture test harness and model Dandelion origin inference under Sybil/collusion budgets.
4. Continue the ERC-8525 review with a complete state-machine/backend audit and adversarial tests for holder withholding, invalid shares, contribution substitution/replay, quorum semantics, and reorg handling.
5. Define SolverNet's threshold/corruption model and authenticated contribution envelope before selecting a threshold library or release state machine.
6. Continue from the PQC standards baseline into implementation/library audits, including FHE, ZK, and threshold components; then select one narrow proof-of-concept path only after the enforcement model is credible.
7. Review CNetAI.heavy separately before selecting any code for migration.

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
