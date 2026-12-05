# ADR-0002: Privacy-preserving node networking and downgrade policy

- Status: Accepted as a research and product requirement; implementation not started
- Date: 2026-12-05
- Scope: Node transport, peer discovery, gossip propagation, bootstrap, and degraded-mode behavior

## Context

SolverNet is intended to operate in hostile network environments. A node's public IP address, timing, traffic volume, peer graph, bootstrap requests, DNS lookups, and direct connections can reveal sensitive metadata even when application payloads are encrypted.

Transport anonymity is not supplied by payload encryption. Nor does using an anonymity network make a compromised endpoint safe. The node must make its network privacy state visible and must not silently expose a user's network identity after an overlay failure.

## Decision

### 1. Layered transport preference

Research and prototype the following policy:

1. **I2P/i2pd is the preferred default transport** for supported peer-to-peer node traffic. Native integration means the node manages and health-checks a local i2pd process or a clearly configured local service; it does not mean embedding an unaudited router implementation.
2. **Tor is the secondary anonymity transport.** When I2P is unavailable or unhealthy, the node may establish Tor connectivity and use a Dandelion-style propagation protocol for supported gossip.
3. **Direct TCP is a restricted degraded mode**, never an automatic fallback. If both anonymity transports are unavailable, privacy-sensitive traffic is paused by default. A user may explicitly authorize direct TCP for a bounded session after seeing a clear warning and confirming the exposure.

This ordering is a product default to validate through threat modeling and field testing, not a claim that I2P is universally safer or more reliable than Tor.

### 2. Dandelion is a propagation protocol, not a transport

Implement and evaluate Dandelion/Dandelion++ as a gossip-origin privacy layer with distinct stem and fluff phases. Tor is an underlying transport option for the Tor mode; Dandelion must not be described as synonymous with Tor.

The design must specify:
- stem selection, path length, and path rotation
- transition to fluff and broadcast behavior
- peer-selection bias and Sybil resistance assumptions
- timing, batching, and message-size leakage
- behavior under selective forwarding, observation, and collusion
- duplicate suppression, replay handling, and bounded resource use

Do not claim sender anonymity merely because a message traversed a stem path. Quantify the adversary's observation capabilities and residual deanonymization risk.

### 3. Fail-closed downgrade policy

- No silent I2P/Tor-to-TCP downgrade.
- No automatic direct connection for bootstrap, peer discovery, gossip, telemetry, update checks, or error reporting while privacy mode is active.
- If anonymity transports fail, queue or reject privacy-sensitive work according to explicit bounded policies; do not leak it through another interface.
- Direct TCP requires an explicit user action, clear scope, and a visible session indicator.
- The override expires automatically and must not silently persist across restarts or network changes.
- A user can disable direct mode immediately; returning to an anonymity transport requires health checks before sensitive traffic resumes.
- Failure of an overlay must not cause DNS, IPv6, WebRTC-like, QUIC, proxy, or other side-channel bypasses.

### 4. User-facing warning

The warning must be factual and actionable. Suggested copy:

> **Privacy protection unavailable — direct connection not enabled.**
> I2P and Tor are unavailable or unhealthy. The node has paused privacy-sensitive network traffic. If you explicitly enable direct TCP, peers and network observers may be able to learn your public IP address, connection timing, traffic volume, and network relationships. This can expose your location or identity and may create serious personal or legal risk depending on your circumstances. Do not enable direct mode if that exposure is unacceptable. Consider restoring the anonymity service or moving the node to a suitably protected network environment.

Do not tell users that they are definitely being hunted. The node cannot infer that from transport failure. Do not minimize the risk either.

### 5. Leak-resistant system boundaries

The privacy policy applies to the entire node, not only the gossip socket. Audit:
- bootstrap and peer discovery
- DNS resolution and resolver selection
- IPv4, IPv6, UDP, TCP, QUIC, and proxy behavior
- RPC, metrics, tracing, crash reports, and telemetry
- package/update checks and time synchronization
- logs, error messages, and support bundles
- wallet, signing, and application traffic boundaries

Separate public-service endpoints from privacy-sensitive peer traffic. Bind local control interfaces safely. Never assume that routing one socket through an overlay routes every process or subsystem through it.

### 6. Operational state machine

Expose a machine-readable and user-visible state, at minimum:

- `I2P_ACTIVE`
- `TOR_DANDELION_ACTIVE`
- `PRIVACY_NETWORK_UNAVAILABLE`
- `DIRECT_TCP_AUTHORIZATION_REQUIRED`
- `DIRECT_TCP_ACTIVE`
- `RECOVERING_ANONYMITY_TRANSPORT`

Every transition records a reason code and timestamp without logging sensitive destination or identity data. The state machine must be fail-closed on ambiguous health, stale health checks, or partial tunnel failure.

### 7. Security and reliability requirements

- Use supported, maintained I2P and Tor implementations; do not write custom anonymity-network cryptography.
- Verify daemon identity and local control-channel permissions; defend against local port hijacking and malicious service substitution.
- Treat a healthy local SOCKS/I2P proxy port as insufficient proof of end-to-end anonymity transport health.
- Test network partitions, daemon crashes, bootstrap poisoning, malicious peers, DNS failure, IPv6 leakage, route changes, captive portals, clock skew, and recovery races.
- Test that no direct packet is emitted before explicit authorization, including during startup, shutdown, retries, and partial failure.
- Provide reproducible packet-capture tests and an independent leak-test harness.
- Document that endpoint compromise, global traffic correlation, malicious exit/entry infrastructure, and user behavior can still defeat anonymity.

## Alternatives considered

- **Automatic TCP fallback:** rejected. It creates a silent privacy downgrade exactly when a user may be relying on anonymity.
- **Tor only:** not selected as the sole transport; multiple independently operated anonymity systems may improve resilience, but do not eliminate correlation risk.
- **I2P only:** rejected as a single point of transport availability.
- **Dandelion without an anonymity transport:** useful as a propagation privacy layer, but not a substitute for transport protection or a guarantee against a sufficiently capable observer.

## Consequences

- Privacy mode may reduce availability when overlays fail. This is intentional: availability failure must not silently become identity disclosure.
- The node requires an explicit networking state machine, health model, warning UX, and leak-test suite.
- The implementation must be evaluated against realistic adversaries, including peers that collude and observers with broad network visibility.
- No anonymity or safety guarantee is implied until the complete node and its deployment environment have been audited.

## Revisit when

- A transport implementation and supported platform matrix are selected.
- I2P/Tor integration and Dandelion propagation have reproducible packet-level tests.
- The downgrade state machine passes negative tests proving no unauthorized direct traffic.
- An independent reviewer has assessed metadata leakage and operational UX.
