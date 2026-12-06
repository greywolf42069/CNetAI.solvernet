# ApplicationDomain Huff internal review 0001

- Date: 2026-12-06
- Status: Internal source-level review; independent security review not performed
- Reviewed source: `contracts/huff/ApplicationDomain.huff`
- Verification revision: `2ab0d9f386b1f3596d4db72e2abc53b7324d6edd`
- Hosted Huff CI: https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47590196180

## Scope

This review checks selector dispatch, exact calldata length, the three-word ABI copy, uint32 canonicality, preimage ordering and length, output behavior, and agreement with the independent ethers reference. It does not accept the proposed commitment profile, authenticate chain-trust inputs, audit Huff Neo, or establish production readiness.

## Source trace

1. `MAIN` extracts the first four calldata bytes and accepts only `applicationDomain(bytes32,uint32,bytes32)`.
2. The function requires exactly `0x64` calldata bytes: selector plus three 32-byte words.
3. The three words are copied from calldata offset `0x04` to memory `0x20..0x7f`.
4. The namespace-version word at `0x40` is shifted right by 32; any nonzero result reverts. This enforces canonical zero-extension of uint32.
5. The contract writes the application-domain type hash at `0x00`, hashes exactly `0x80` bytes, and returns the 32-byte result.

## Invariants and evidence

| Property | Evidence | Result |
|---|---|---|
| Exact selector | Native unknown-selector test | Pass |
| Exact calldata size | Native short/trailing calldata tests | Pass |
| Canonical uint32 | Native high-bit test | Pass |
| Type hash and ABI word order | Native synthetic profile vector | Pass |
| Independent implementation agreement | ethers 6.17.0 reference vector | Pass |
| All three inputs affect output | Reference-side one-field mutation checks | Pass |

Hosted run 47590196180 completed successfully on source revision 2ab0d9f386b1f3596d4db72e2abc53b7324d6edd. Both baseline and relaxed-jump native test commands passed; the reference script also passed. The native suite contains five tests. The reference checks the type hash, canonical vector, and three independent input mutations.

An earlier intermediate CI run failed in the native test step because the first draft incorrectly expected a zero digest for a zero namespace version. A Keccak digest is not zero merely because one preimage word is zero. That invalid expectation was removed. Zero is still accepted as a canonical uint32 and hashed; version registration policy is outside this pure derivation primitive.

## Deliberate boundaries

- No check proves `chainTrustProfileHash` corresponds to an authenticated or verifier-pinned chain.
- No registry enforces application-ID uniqueness or namespace-version lifecycle.
- Zero application IDs, zero namespace versions, and zero trust hashes are hashed rather than semantically rejected.
- No storage, logs, external calls, or state transitions exist.
- The commitment profile remains proposed, not accepted.
- No independent security review has been performed.

## Conclusion

The current implementation matches the candidate preimage vector and enforces its narrow ABI contract. The result is only a deterministic hash. Consumers must authenticate and pin the trust-profile input and apply namespace lifecycle policy independently.
