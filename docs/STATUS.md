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
| Privacy-preserving networking | Architecture proposed; implementation not started | I2P/Tor transport integration, Dandelion propagation, explicit downgrade state machine, and packet-level leak tests reviewed |
| Cryptographic standards review | Not started | Candidate algorithms mapped to current standards and deployment constraints |
| FHE backend evaluation | Not started | Reproducible benchmark and security/maturity assessment |
| Functional/capability enforcement research | Not started | Demonstrated enforcement model; signed policy alone is insufficient |
| ZK proof system evaluation | Not started | Soundness, setup, verifier cost, proof size, and circuit constraints measured |
| Threshold model | Not started | Explicit corruption threshold and liveness assumptions |
| EVM interface | Not implemented | Versioned interface, domain separation, replay rules, and tests |
| Private collateral PoC | Not implemented | End-to-end adversarial acceptance tests pass |
| Source migration | Blocked pending audit | Component-level provenance, license, secret, and artifact review |
| Production readiness | Not started | Independent security review and explicit release authorization |

## Accepted working decisions

- `docs/decisions/ADR-0001-project-boundaries.md` — project boundaries and cryptographic composition.
- `docs/decisions/ADR-0002-privacy-preserving-networking.md` — layered I2P/Tor networking, Dandelion-style propagation, and no silent direct-TCP downgrade.

These are architecture decisions and research requirements, not implementation evidence or production security claims.

## Immediate next actions

1. Expand the threat model to include network observers, malicious peers, Sybil behavior, traffic correlation, endpoint compromise, and local daemon substitution.
2. Define and test the networking state machine, including proof that no direct packet is emitted before explicit user authorization.
3. Build a standards/library comparison for PQ signatures, KEMs, symmetric encryption, FHE, ZK, and threshold components.
4. Select one narrow end-to-end proof-of-concept path only after the enforcement model is credible.
5. Establish reproducible benchmarks and a plaintext reference oracle.
6. Review CNetAI.heavy separately before selecting any code for migration.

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
