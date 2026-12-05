# ADR-0001: Project boundaries and cryptographic composition

- Status: Accepted as an initial working boundary; subject to revision
- Date: 2026-12-05

## Context

CNET is intended to provide narrowly authorized, verifiable operations over protected data with EVM integration. This is not achieved by selecting a collection of strong algorithms and wiring them together. Each primitive has a distinct security function, and the composition must be specified against an explicit adversary.

## Decision

1. SolverNet is a separate development repository. The original CNetAI.heavy repository remains untouched.
2. No source migration occurs until the candidate component has known provenance, a license review, secret/artifact checks, and a reproducible test baseline.
3. No custom implementation of a cryptographic primitive is planned for the first proof of concept.
4. Algorithm selection is deferred until current standards, implementation maturity, side-channel posture, audit history, platform support, and performance are evaluated.
5. A capability's authorization semantics must be enforced by the cryptographic protocol or by a clearly stated trusted component. A signed capability document by itself is not proof that a malicious evaluator cannot perform unauthorized computations.
6. FHE, functional encryption, ZK proofs, threshold cryptography, signatures, KEMs, and authenticated encryption must be treated as separate building blocks with explicit interfaces and assumptions.
7. EVM contracts should verify compact statements and enforce authorization/state transitions; expensive cryptographic computation should remain off-chain unless measured evidence supports on-chain execution.

## Consequences

- Early work prioritizes threat modeling and a cryptographic composition study over feature coding.
- “Post-quantum” is not a blanket property of the system. Every relevant primitive, parameter set, signature, key exchange, proof system, and upgrade path needs its own assessment.
- Any claim that plaintext is hidden from operators must account for keys, decryption shares, outputs, metadata, logs, memory, side channels, and collusion.
- The first demo may need to narrow its promise if the desired capability semantics cannot be enforced by available constructions.

## Revisit when

- A standards/library evaluation identifies a concrete, supportable primitive stack.
- A threat-model review finds that the proposed trust assumptions are unacceptable.
- A prototype demonstrates a better enforcement architecture.
