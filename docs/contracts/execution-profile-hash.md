# ExecutionProfileHash

> **Status:** Candidate Huff primitive; implements a proposed profile, not an accepted protocol specification  
> **Canonical source:** `contracts/huff/ExecutionProfileHash.huff`  
> **Reference:** `test/reference/execution-profile-reference.mjs`  
> **Last updated:** 2026-12-06

## Why this contract exists

The capability operation identity commits to an execution profile, but the profile itself needs an exact canonical encoding. For the first private-collateral proposal, the declared operation is intentionally narrow: a threshold predicate and a Boolean-only output mode.

This primitive derives:

```
CollateralThresholdExecutionV1(uint8 predicate,uint8 outputMode)
```

The candidate v1 values are `predicate = 1` for unsigned `balance >= minimumBalance`, and `outputMode = 1` for Boolean-only disclosure.

## What it does not establish

The hash is only a commitment to two declared enum-like values. It does not enforce the predicate, prevent repeated queries, constrain an evaluator, prove a result, or ensure that only a Boolean is disclosed. Those properties require an actual execution and disclosure mechanism with a separate threat model.

## ABI and encoding

The function accepts exactly two ABI words after the selector. Both are uint8 and must be canonically zero-extended; any high bits cause a revert. The preimage is exactly three ABI words: the type hash, predicate, and output mode.

Candidate type hash:

`0xc51aa9f838ed899fa554c52e418ad7a95b47a6dde158123119378afbbcc49867`

The synthetic profile vector derives:

`0x195497d72ab530f2771296414b0530fcc32f4cfe9f96312a4a7a4198da2f6dee`

## Security invariants

| ID | Invariant | Enforcement | Falsifying test |
|---|---|---|---|
| EP-INV-001 | Only the declared selector is accepted | MAIN dispatch | Unknown selector |
| EP-INV-002 | Exactly two ABI words follow the selector | Exact calldata-size check | Short and trailing calldata |
| EP-INV-003 | Both fields are canonical uint8 values | High-bit checks | Non-canonical predicate/output mode |
| EP-INV-004 | Both values affect the typed hash | Fixed three-word preimage | Native vector and ethers mutation checks |

## Huff implementation notes

- Exact calldata length: `0x44` bytes.
- Memory `0x00..0x1f`: type hash.
- Memory `0x20..0x5f`: predicate and output-mode words.
- Hash length: `0x60` bytes.
- No storage, logs, loops, external calls, or delegatecalls.
- Zero values are canonically encoded and hashed; semantic enum validity is not enforced by this derivation-only component.

## Open questions

- The commitment profile remains proposed, not accepted.
- The enum assignments and whether additional predicate/output modes should exist require protocol review.
- No execution engine, proof system, query budget, or disclosure gate is implemented.
- No independent security review has been performed.

## Testing and provenance

The native suite is designed to cover the pinned vector, non-canonical values for both uint8 fields, unknown selector, short calldata, and trailing calldata. The ethers 6.17.0 reference independently recomputes the type hash and candidate vector and mutates both fields.

Hosted Huff CI run [47590553157](https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47590553157) passed on corrected source revision `4d4615e15c7b4977130f5ef3636ecba462fc03b3`: baseline and relaxed-jump compilation/tests plus the ethers 6.17.0 reference. The native suite contains six tests; the reference checks the type hash, canonical vector, and two field mutations. The initial implementation used an incorrect 248-bit shift and failed the non-canonical uint8 tests in run [47590513366](https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47590513366). The check was corrected to shift by 8 bits; the failure and correction are documented in `docs/research/EXECUTION-PROFILE-HASH-HUFF-INTERNAL-REVIEW-0001.md`. Independent security review remains outstanding.

## Decision log

| Date | Change | Evidence |
|---|---|---|
| 2026-12-06 | Added candidate execution-profile derivation as a separate Huff primitive | Proposed private-collateral profile V1 |
