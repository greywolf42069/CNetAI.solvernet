# SolverNet Threat Model v0

- Status: Initial design baseline; not a completed security analysis
- Date: 2026-12-05
- Scope: Cryptographic capability execution and EVM-facing verification

## 1. Security posture

SolverNet assumes a hostile environment. Any operator, service, relayer, host, storage provider, network participant, application integrator, or user-supplied input may be malicious or compromised.

Multiple parties may collude. Infrastructure may be surveilled, censored, coerced, or attacked. Implementations may contain bugs. Keys may be exposed. Contracts may be adversarial. Attackers may exploit differences between a primitive's formal guarantee and the system-level guarantee claimed by an application.

This is a design posture, not a claim that every component can be made trustless or that all attacks can be prevented.

We do not assume an honest majority unless a specific protocol explicitly requires one, states its threshold, and documents the consequences when that assumption fails.

## 2. Adversaries

The design must consider at least:

- A malicious evaluator attempting unauthorized computations or plaintext recovery.
- Colluding evaluators, key holders, trustees, or threshold participants.
- A compromised host, runtime, build pipeline, dependency, or update channel.
- A malicious or censoring relayer, RPC provider, sequencer, or network intermediary.
- A malicious data owner submitting malformed, crafted, replayed, or strategically selected inputs.
- A malicious capability issuer or delegate attempting privilege escalation.
- A malicious recipient attempting to infer secrets from outputs, timing, errors, proofs, or repeated queries.
- A malicious contract or application integrating SolverNet incorrectly.
- An external observer correlating metadata, traffic, timing, identities, and public-chain activity.
- A financially motivated attacker exploiting economic incentives, denial of service, griefing, or protocol edge cases.

## 3. Security objectives

### 3.1 Confidentiality

Protect plaintext, keys, intermediate values, and sensitive metadata against parties not explicitly authorized to receive them.

Confidentiality analysis must include:
- key generation, storage, distribution, rotation, backup, and destruction
- decryption shares and collusion thresholds
- memory, crash dumps, logs, telemetry, and debugging interfaces
- side channels and access-pattern leakage
- chosen-input and chosen-query attacks
- output and repeated-query inference
- traffic analysis and metadata correlation

Encryption at rest or in transit alone does not establish confidentiality during computation.

### 3.2 Cryptographic authorization

A grant must be bound to the intended subject, operation, data, application, chain, contract, and validity window.

A signed capability object is an authenticated statement of policy; it does not by itself force a malicious evaluator to obey that policy. Enforcement must come from the selected cryptographic construction, a verifiable execution mechanism, or an explicitly acknowledged trusted boundary.

### 3.3 Verifiability

A relying contract or user must be able to verify the relevant claim without trusting the operator's assertion.

Proofs must bind to the correct input commitments, computation, policy, domain, and execution context. Verification must fail closed on malformed, stale, replayed, or context-mismatched proofs.

### 3.4 Bounded disclosure

The system must define what outputs are revealed and analyze what can be inferred from them. A narrow output is not automatically non-leaking. Repeated queries, adaptive inputs, error behavior, and timing can reveal sensitive information.

### 3.5 Integrity and replay resistance

Authorization and execution must resist tampering, substitution, cross-chain replay, cross-contract replay, stale state, nonce reuse, and confused-deputy attacks.

### 3.6 Availability and recoverability

Assume attackers can censor, delay, withhold shares, flood requests, exhaust proof generation, or make a dependency unavailable. Define safe failure, recovery, key rotation, revocation, and migration procedures.

Availability cannot be guaranteed against every network-level attacker; the system must avoid turning availability failures into confidentiality or authorization failures.

## 4. Non-goals and honest limits

- “Trustless” is not a substitute for a precise trust model.
- FHE does not automatically enforce which functions an evaluator may compute.
- ZK proves a statement relative to a circuit, public inputs, setup assumptions, and implementation; it does not prove that the statement captures the user's intent.
- Threshold cryptography changes the compromise threshold; it does not make collusion impossible.
- Post-quantum algorithms do not protect classical implementation bugs, weak randomness, key theft, side channels, or protocol mistakes.
- Smart contracts cannot independently verify arbitrary off-chain behavior unless the relevant claim is represented in a sound proof or an explicit trust assumption.
- A compromised endpoint can expose data before encryption or after decryption.
- No system can prevent a legitimately authorized recipient from copying or misusing information they are allowed to learn.

## 5. Required adversarial questions for every feature

Every feature proposal must answer:

1. What assets are protected?
2. Who can attack, and which parties can collude?
3. What exact security property is promised?
4. Which cryptographic or systems mechanism enforces it?
5. What assumptions does that mechanism require?
6. What can an attacker learn from outputs, errors, timing, and metadata?
7. Can an attacker replay, reorder, substitute, censor, or selectively abort?
8. What happens when a key, operator, dependency, or endpoint is compromised?
9. How is compromise detected, contained, and recovered from?
10. Which tests or proofs provide evidence, and what remains untested?

## 6. Architecture consequences

The following are requirements for research and design, not claims that they have already been implemented:

- Minimize plaintext exposure and the number of components that ever handle plaintext.
- Prefer cryptographic enforcement over operator promises and application conventions.
- Use domain-separated, context-bound authorization and proof statements.
- Treat key lifecycle and revocation as first-class protocol components.
- Design for threshold compromise analysis; state the exact corruption threshold.
- Make policy, circuit, parameter, and verifier versions explicit and upgradeable without ambiguous interpretation.
- Fail closed when authorization, proof verification, key state, or policy state is unavailable or inconsistent.
- Make outputs and metadata part of the threat model, not an afterthought.
- Separate user-controlled secrets from public-chain state and operational telemetry.
- Require reproducible builds, dependency provenance, and independent review for security-critical components.
- Avoid custom cryptographic primitives in the initial implementation.

## 7. Mandatory attack classes

The security test plan must include, where applicable:

- capability forgery, privilege escalation, delegation abuse, and revocation races
- replay across time, chain, contract, account, and protocol version
- ciphertext substitution, malleability, and invalid-ciphertext behavior
- chosen-plaintext, chosen-ciphertext, and adaptive-query attacks
- collusion at and beyond the declared threshold
- malformed proof, circuit mismatch, public-input substitution, and verifier confusion
- key compromise, rotation races, stale keys, and partial key loss
- side-channel and metadata leakage
- denial of service, selective abort, censorship, and resource exhaustion
- dependency compromise, build substitution, and malicious updates
- integer, serialization, domain-separation, and cross-language encoding inconsistencies
- economic manipulation and griefing of any incentive or fee mechanism

## 8. Acceptance rule

A feature is not security-ready because its happy-path test passes. It must have:
- a written threat model
- explicit assumptions and non-goals
- positive and negative tests
- adversarial and mutation tests appropriate to the feature
- reproducible build and test evidence
- documented residual risks
- independent review proportionate to the impact

No production security claim or irreversible deployment follows from this document alone.


## 9. Network identity and traffic-analysis threat model

The node must treat network metadata as sensitive. Payload encryption does not hide source IP addresses, connection timing, traffic volume, peer relationships, bootstrap behavior, DNS queries, or correlation with public-chain activity.

The networking design will evaluate:
- local and global passive observers
- malicious peers and colluding peer sets
- Sybil peers attempting to dominate peer selection
- traffic correlation across I2P, Tor, and public-chain events
- malicious or compromised I2P/Tor daemons, local proxies, and bootstrap sources
- DNS, IPv6, UDP, TCP, QUIC, telemetry, update, and crash-report leaks
- endpoint compromise and user/application behavior outside the node's control

The working transport policy is documented in ADR-0002:
- I2P/i2pd is the preferred default transport to evaluate.
- Tor is the secondary anonymity transport.
- Dandelion-style stem/fluff propagation is a gossip privacy layer, not a transport and not an anonymity guarantee by itself.
- Direct TCP is never an automatic fallback from an anonymity transport.
- If anonymity transports fail, privacy-sensitive traffic pauses unless the user explicitly authorizes a bounded direct-TCP session after a clear warning.

A direct-TCP warning must describe observable exposure accurately: peers and network observers may learn the public IP, timing, traffic volume, and network relationships. The software must not assert that a user is personally being hunted because it cannot infer that fact from a transport failure.

Required network acceptance tests:
1. Kill or partition i2pd and verify Tor mode is selected without direct packets.
2. Kill or partition Tor and verify privacy-sensitive traffic pauses.
3. Exercise startup, restart, shutdown, retry, route-change, and partial-failure races; verify no unauthorized direct packet is emitted.
4. Capture and inspect DNS, IPv4, IPv6, UDP, TCP, QUIC, telemetry, bootstrap, and update traffic.
5. Simulate malicious peers, Sybil concentration, selective forwarding, and traffic observation.
6. Verify direct TCP requires a fresh explicit authorization, displays a persistent state indicator, and expires as specified.
7. Verify recovery to an anonymity transport before privacy-sensitive traffic resumes.

Residual limits must be stated: anonymity networks do not defeat every global traffic-correlation adversary, compromised endpoints, malicious applications, or user actions that disclose identity. No network privacy claim is production-ready without independent packet-level testing and review.
