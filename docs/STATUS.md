# Project status

Last updated: 2026-12-05

This file tracks verified state, not aspiration. A proposal is not an implementation, and an implementation is not a security claim.

## Repository baseline

| Item | Status | Evidence |
|---|---|---|
| Repository | Private, empty at initialization | GitHub repository metadata |
| Default branch | `main` | GitHub repository metadata |
| Initial charter | Committed | Commit `d9f4be76e3ba8b8134ca052b71fd91fe503d27da` |
| Source imported from CNetAI.heavy | No | No source migration performed |
| License selected | No | Pending provenance and policy review |

## Workstream gates

| Workstream | State | Exit condition |
|---|---|---|
| Product and threat model | In progress | Assets, adversaries, trust assumptions, leakage, and non-goals reviewed |
| Cryptographic standards review | Not started | Candidate algorithms mapped to current standards and deployment constraints |
| FHE backend evaluation | Not started | Reproducible benchmark and security/maturity assessment |
| Functional/capability enforcement research | Not started | Demonstrated enforcement model; signed policy alone is insufficient |
| ZK proof system evaluation | Not started | Soundness, setup, verifier cost, proof size, and circuit constraints measured |
| Threshold model | Not started | Explicit corruption threshold and liveness assumptions |
| EVM interface | Not started | Versioned interface, domain separation, replay rules, and tests |
| Private collateral PoC | Not started | End-to-end adversarial acceptance tests pass |
| Source migration | Blocked pending audit | Component-level provenance, license, secret, and artifact review |
| Production readiness | Not started | Independent security review and explicit release authorization |

## Immediate next actions

1. Define the threat model and what “operator cannot see plaintext” means under malicious operators, collusion, side channels, and chosen-input attacks.
2. Build a standards/library comparison for PQ signatures, KEMs, symmetric encryption, FHE, ZK, and threshold components.
3. Select one narrow end-to-end proof-of-concept path only after the enforcement model is credible.
4. Establish reproducible benchmarks and a plaintext reference oracle.
5. Review CNetAI.heavy separately before selecting any code for migration.

## Evidence policy

For every material implementation change, record:
- exact repository commit and changed paths
- compiler/toolchain and dependency versions
- commands and environment used
- test names, counts, and pass/fail results
- adversarial tests and negative cases
- benchmark methodology and raw outputs
- known limitations and untested assumptions

Do not report a test as passed unless it was run against the stated commit.
