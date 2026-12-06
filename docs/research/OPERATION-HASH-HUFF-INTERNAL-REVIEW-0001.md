# OperationHash Huff internal review 0001

- Date: 2026-12-06
- Status: Internal source-level review; independent security review not performed
- Reviewed source: `contracts/huff/OperationHash.huff`
- Verification revision: `cd67a83bbc16da3a28c54ab78eefc5fae884da5d`
- Hosted Huff CI: https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47590380989

## Scope

This review checks selector dispatch, exact calldata length, five-word argument copying, preimage ordering and length, output behavior, and agreement with the independent ethers reference. It does not accept the proposed commitment profile, authenticate schemas or execution semantics, audit Huff Neo, or establish production readiness.

## Source trace

1. `MAIN` extracts the first four calldata bytes and accepts only `operationHash(bytes32,bytes32,bytes32,bytes32,bytes32)`.
2. The function requires exactly `0xa4` calldata bytes: selector plus five ABI words.
3. The five words are copied from calldata offset `0x04` to memory `0x20..0xbf`.
4. The operation type hash is written at `0x00`.
5. Exactly `0xc0` bytes are hashed and the resulting 32-byte word is returned.

All arguments are bytes32, so no narrower-word canonicality checks are needed. The exact-length check prevents truncation and trailing-data ambiguity.

## Invariants and evidence

| Property | Evidence | Result |
|---|---|---|
| Exact selector | Native unknown-selector test | Pass |
| Exact calldata size | Native short/trailing calldata tests | Pass |
| Fixed preimage size and order | Native synthetic profile vector | Pass |
| Independent implementation agreement | ethers 6.17.0 reference vector | Pass |
| All five fields affect output | Reference-side one-field mutation checks | Pass |

Hosted run 47590380989 completed successfully on source revision cd67a83bbc16da3a28c54ab78eefc5fae884da5d. Baseline and relaxed-jump compilation and native tests passed; the ethers reference passed. The native suite contains four tests. The reference checks the type hash, canonical vector, and five independent input mutations.

## Deliberate boundaries

- The operation ID is not registered or proven unique.
- Schema hashes and executionProfileHash are opaque identifiers; this contract does not validate their preimages or semantics.
- A hash does not prove that an evaluator ran or obeyed an operation.
- Zero values are hashed rather than semantically rejected.
- No storage, logs, external calls, loops, or state transitions exist.
- The commitment profile remains proposed, not accepted.
- No independent security review has been performed.

## Conclusion

The implementation matches the candidate six-word preimage and enforces the narrow fixed-width ABI contract. The result is a deterministic identifier only; authorization and execution enforcement remain separate protocol responsibilities.
