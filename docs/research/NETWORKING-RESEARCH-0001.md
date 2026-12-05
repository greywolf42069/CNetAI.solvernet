# Networking Research Note 0001: What I2P, Tor, and Dandelion Actually Guarantee

- Status: Research baseline; independent review required
- Date: 2026-12-05
- Applies to: ADR-0002
- No implementation is authorized by this note

## Executive finding

The proposed I2P -> Tor/Dandelion -> explicit direct-TCP policy is a useful fail-closed product direction, but it is not yet a complete anonymity architecture. The protocols protect different layers and expose different metadata. SolverNet must not treat them as interchangeable anonymity modes or claim that their composition automatically multiplies privacy.

The most important distinction is between:
- transport confidentiality and integrity
- hiding a user's network address from a destination
- hiding that a machine participates in an anonymity network
- hiding which application destination or peer is associated with a router
- hiding the origin of a particular gossip message
- resisting a global or strategically placed traffic observer

Each needs its own threat model and test.

## 1. I2P implications

I2P distinguishes the router participating in the network from application destinations hosted by that router. The router's participation and network address are not necessarily hidden from other I2P routers. Its application destinations are designed to provide a different privacy boundary.

The I2P documentation also states that I2P is not a general-purpose outproxy network and warns that applications can leak identifying information in their own protocol content even when connection routing uses I2P.

Consequences for SolverNet:
- Do not claim that using I2P hides the fact that a host runs I2P.
- Do not expose an application's I2P destination as a stable public identity unless the feature explicitly requires a public service.
- Use separate I2P destinations and client tunnels for logically separate SolverNet roles where supported.
- Never assume that placing a generic application behind a SOCKS proxy makes it safe. Prefer an application-specific I2P integration with strict destination and protocol handling.
- Do not use an I2P outproxy as a generic route to clearnet peers.
- Evaluate the actual i2pd implementation, supported APIs, release cadence, and packaging model before choosing native process management or embedding.

References:
- I2P FAQ: https://i2p.net/en/docs/overview/faq/
- I2P SOCKS guidance: https://www.i2p.net/en/docs/api/socks/
- I2P architecture overview: https://www.i2p.net/en/docs/overview/intro/
- I2P threat model: https://www.i2p.net/en/docs/overview/threat-model/

## 2. Tor implications

Tor protects traffic through onion-routing circuits, but it does not defeat an adversary able to observe and correlate traffic at both ends. Timing correlation remains a documented limitation.

Tor stream isolation matters: logically unrelated streams should not share circuits because a hostile exit or observer may correlate them. SolverNet should use distinct isolation profiles for independent privacy domains and must not assume a SOCKS connection alone provides the intended separation.

Consequences:
- Use Tor onion services for inbound SolverNet service endpoints where the product needs reachable services without a public clearnet listener.
- Use Tor client circuits for outbound Tor-mode peer traffic, with explicit isolation tokens or separate Tor instances where necessary.
- Do not mix public update checks, telemetry, wallet traffic, and private gossip in a shared circuit.
- Keep Tor control interfaces local and access-controlled.
- Document that Tor does not protect against global traffic correlation, endpoint compromise, or application-level identity disclosure.

References:
- Tor: attacks on onion routing: https://support.torproject.org/about-tor/security/attacks-on-onion-routing/
- Tor specification: stream isolation: https://spec.torproject.org/path-spec/stream-isolation.html

## 3. Dandelion++ implications

Dandelion++ is a gossip-origin privacy protocol with stem and fluff phases. It is not a transport and does not encrypt or anonymize the network path by itself. Its guarantees depend on topology, propagation behavior, peer selection, and adversary assumptions.

Published analysis of cryptocurrency P2P anonymity schemes has found that colluding peers can substantially reduce origin uncertainty for Dandelion and Dandelion++ configurations. Therefore, SolverNet must not describe Dandelion++ as hiding transaction origin against arbitrary collusion.

Consequences:
- Scope Dandelion-style propagation to specific origin-sensitive gossip classes, not every network message by default.
- Define stem forwarding, fluff transition, randomization, path selection, timeouts, duplicate handling, and selective-abort behavior.
- Model Sybil placement and colluding peers explicitly.
- Evaluate Bayesian origin inference and report posterior origin distributions or entropy under stated attacker budgets.
- Compare direct I2P propagation, Tor transport alone, Dandelion over Tor, and alternative propagation strategies.
- Avoid claiming that combining Dandelion with Tor automatically yields additive anonymity. Composition must be evaluated experimentally and analytically.

References:
- Dandelion++ paper: https://doi.org/10.1145/3224424
- NDSS study of P2P anonymity schemes: https://www.ndss-symposium.org/ndss-paper/on-the-anonymity-of-peer-to-peer-network-anonymity-schemes-used-by-cryptocurrencies/

## 4. Revised logical architecture

The implementation should separate these layers:

1. **Application identity layer** — distinct identities/destinations for node control, private gossip, public services, and any wallet-facing functions.
2. **Propagation layer** — message-origin privacy policy, including optional Dandelion++-style stem/fluff for selected gossip classes.
3. **Overlay transport layer** — I2P or Tor, with per-domain isolation and independent health state.
4. **Network egress enforcement layer** — host firewall or sandbox policy that prevents accidental direct egress from privacy-sensitive processes.
5. **User consent and state layer** — visible privacy mode, reason codes, direct-mode authorization, expiration, and recovery.

Do not conflate a process-level proxy setting with an egress security boundary. A fail-closed implementation should combine application routing with an enforceable network policy (for example, a dedicated network namespace/container policy or platform firewall rules). The exact cross-platform mechanism is an implementation decision after supported platforms are selected.

## 5. Revised mode semantics

The initial product mode names remain:
- `I2P_ACTIVE`
- `TOR_DANDELION_ACTIVE`
- `PRIVACY_NETWORK_UNAVAILABLE`
- `DIRECT_TCP_AUTHORIZATION_REQUIRED`
- `DIRECT_TCP_ACTIVE`
- `RECOVERING_ANONYMITY_TRANSPORT`

But the state machine must also track:
- which application traffic class is active
- which overlay instance and isolation domain owns the traffic
- whether inbound reachability is required
- whether the node is publishing any stable destination
- last verified egress-policy check
- whether the host-level egress guard is enforced

A single global `I2P_ACTIVE` flag is insufficient if one subsystem is tunneled while another leaks directly.

## 6. Egress invariant

For every privacy-sensitive traffic class:

> No packet may leave through a non-approved interface or route unless a fresh, explicit user authorization exists for that traffic class and session.

This must be enforced below the application routing layer. A proxy crash, DNS error, daemon restart, IPv6 route, QUIC retry, telemetry worker, or update process must not bypass it.

The test harness must observe actual packets at the host boundary, not infer safety from application logs.

## 7. Research tasks before implementation

1. Select supported operating systems and packaging constraints.
2. Evaluate i2pd lifecycle management, local control API, tunnel configuration, destination lifecycle, and update trust.
3. Evaluate Tor daemon lifecycle, onion-service support, SOCKS isolation, control-port security, and circuit health.
4. Specify distinct traffic classes and identity separation.
5. Choose host-level egress enforcement per supported platform.
6. Define Dandelion++ threat assumptions and whether it adds measurable protection over the overlay alone.
7. Build a packet-capture integration test harness with IPv4, IPv6, UDP, TCP, DNS, QUIC, telemetry, bootstrap, and update probes.
8. Run adversarial simulation with Sybil peers and colluding observers; report residual origin uncertainty.
9. Obtain independent privacy/security review before any anonymity claim.

## 8. Acceptance criteria

The networking design is not ready for implementation approval until:
- no direct egress is possible from privacy-sensitive processes without explicit authorization
- each traffic class has a documented identity and route
- Tor stream isolation is demonstrated
- I2P destination and router-identity exposure is accurately documented
- daemon failure, restart, race, and partial tunnel failure tests pass at packet level
- Dandelion claims are supported by an explicit adversary model and measured evaluation
- users can understand the active privacy state and its limitations
- the product never claims that a transport failure proves a user is being targeted

## 9. Status

This note refines ADR-0002. It does not authorize implementation, select a final transport library, or establish a production anonymity guarantee.
