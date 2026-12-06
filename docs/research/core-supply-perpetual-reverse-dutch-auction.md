# Core Supply Reserve: Perpetual Reverse Dutch Auction

**Status:** Research proposal; not an adopted tokenomics or deployment decision.
**Date:** 2026-12-06

## Proposal

Separate the eventual token supply into independently specified buckets:

1. **Fair-launch allocation** — the amount explicitly designated for the fair launch, governed by a separately published distribution specification.
2. **Promotional / ecosystem allocations** — any explicitly authorized amounts, with recipients, caps, vesting or release rules, and accounting recorded separately.
3. **Core reserve** — all supply not assigned to the preceding buckets. The proposal is to escrow this reserve in a perpetual reverse Dutch auction mechanism rather than make it an opaque discretionary treasury.

The reserve auction should be a native protocol component or a precisely specified system contract whose state transitions and settlements are committed to canonical SolverNet history. The goal is that an observer can reconstruct the auction's price path, inventory, fills, and settlement history from SolverNet's own records, without depending on a third-party price feed to explain how the reserve was sold.

This proposal does not set the total supply, bucket percentages, quote asset, initial price, floor, decay curve, or launch schedule. Those remain explicit open parameters.

## Meaning of "private"

The word *private* needs a precise interpretation before implementation.

An ordinary public-chain contract is not private: calldata, storage, events, balances, and auction activity are generally observable. A contract address being obscure, an ABI being unpublished, or a UI hiding the auction does not provide confidentiality.

There are two materially different designs:

- **Restricted-control reserve:** the reserve is held by a system contract with no discretionary withdrawal path; anyone meeting the published auction rules may participate. The reserve's existence and auction state remain publicly auditable. This is the safer default interpretation.
- **Cryptographically private auction:** bidder identities, orders, or selected auction fields are hidden while correctness and settlement remain verifiable. This requires a defined privacy construction (for example, commitments plus zero-knowledge proofs, or another reviewed mechanism), threat model, disclosure policy, and recovery path. It must not be implied by merely calling a contract private.

The proposal should not use hidden operator discretion as a substitute for cryptographic privacy.

## Reverse Dutch auction semantics

A reverse Dutch auction for reserve inventory is a seller-side descending-price mechanism: a published ask starts at a configured level and decreases according to a deterministic schedule until a buyer accepts, subject to the remaining inventory and settlement rules.

The contract must define, without ambiguity:

- price units and quote-asset denomination;
- start price, minimum price, decay function, precision, and rounding direction;
- whether a fill resets the clock, starts a new tranche, or leaves the current price unchanged;
- maximum fill size, minimum fill size, partial-fill behavior, and inventory accounting;
- whether concurrent fills in one block receive the same price and how ordering affects execution;
- auction pause conditions, if any, and who (if anyone) can trigger them;
- treatment of failed settlement, reorgs, epoch transitions, and chain halt/recovery;
- whether proceeds are burned, retained, distributed, or routed to a separately specified sink;
- whether the reserve can ever be replenished (default research assumption: no, absent a separately authorized issuance rule).

"Perpetual" should mean the mechanism has no arbitrary calendar end date while inventory remains and the chain is operating—not that price can decay forever without a floor, or that it must sell at any price. At the floor, the system needs an explicit terminal policy: remain available at the floor, stop accepting fills, or enter a governed review state. The policy must be deterministic.

## Native price history and valuation boundaries

The canonical history should commit to enough information to reproduce every price quote and accepted fill:

- auction configuration/version and its activation commitment;
- deterministic price inputs (canonical height or timestamp, tranche/epoch state, and relevant parameters);
- inventory before and after each fill;
- quote amount, base amount, effective execution price, fees, and rounding;
- settlement asset and transfer results;
- transaction ordering and finality status.

A deterministic auction price is a **protocol-native reserve ask**, not proof of external market value, liquidity, or purchasing power. SolverNet can make its own issuance and reserve-sale history independently auditable; it cannot make external demand or redemption value exist by recording an ask price. Any UI or API should distinguish reserve ask, last fill, volume-weighted realized price, external venue prices, and any derived reference price.

Avoid an external oracle in the core price-decay function if the objective is deterministic native price formation. If the quote asset itself is externally priced, however, its external valuation remains a separate dependency. Denominating the ask in SOLVER itself would be circular for a sale intended to establish SOLVER's price; the quote asset must be chosen deliberately.

## Invariants and adversarial review

Before implementation, specify and test at least:

1. **Supply conservation:** fair-launch allocation + promotional allocations + core reserve + any other explicitly authorized buckets equals the fixed genesis allocation; no bucket can silently exceed its cap.
2. **No hidden mint path:** reserve sales transfer already-accounted supply; they do not mint new supply.
3. **No discretionary reserve drain:** no owner/admin path can transfer reserve inventory around the auction. Any emergency path must be narrowly scoped, delayed, observable, and separately governed—or omitted.
4. **Deterministic pricing:** identical canonical state and height produce identical quote output on every validating node.
5. **Monotonicity:** absent a documented reset/new tranche, the ask never increases as the decay input advances; integer rounding cannot create upward price steps.
6. **Fill conservation:** base inventory debited equals the amount delivered; quote received equals the specified cost after explicit fees and rounding.
7. **Concurrency safety:** two fills competing for the final inventory cannot oversell; transaction ordering is consensus-deterministic.
8. **No free optionality:** users cannot selectively exploit stale quotes, reorgs, timestamp manipulation, or rounding boundaries to obtain a better-than-specified fill.
9. **Pause and recovery safety:** chain halt, epoch changes, and recovery do not silently reset the clock or rewrite prior fills.
10. **Privacy claims match implementation:** public fields are documented; hidden fields have a concrete cryptographic guarantee and leakage analysis.

## Open decisions

- What exactly does "private" mean: restricted-control escrow or cryptographically private bidding?
- What is the fixed total supply and the exact fair-launch/promotional/core-reserve split?
- What asset is accepted as quote currency, and what does the protocol do with proceeds?
- Is the reverse Dutch curve continuous by height, by timestamp, or by a canonical epoch clock? Height is deterministic but block production rate affects wall-clock decay; timestamps are wall-clock-like but require bounded consensus semantics.
- Does each fill create a new tranche, or does all reserve inventory share one global curve?
- What is the floor policy and who, if anyone, can change parameters?
- Are promotional allocations fixed at genesis or governed by later, separately committed allocations?

## Recommended research sequence

1. Freeze terminology and supply-accounting invariants before choosing percentages.
2. Specify the auction as a pure deterministic state machine, including integer arithmetic and all rounding.
3. Model adversarial fills, timestamp/height behavior, reorgs, and terminal inventory cases.
4. Compare public-auditable restricted-control escrow with cryptographically private designs; do not conflate them.
5. Implement a reference model and property-based tests before writing a system contract.
6. Only then evaluate contract/runtime integration and the canonical history record schema.

No contract, token allocation, supply amount, price curve, or launch promise is implemented by this research note.
