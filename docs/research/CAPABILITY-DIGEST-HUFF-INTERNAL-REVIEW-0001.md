# CapabilityDigest Huff internal review 0001

- Date: 2026-12-05
- Status: Internal source-level review; independent security review not performed
- Reviewed source: `contracts/huff/CapabilityDigest.huff`
- Source revision: `345b22109877762249d152d04f6fd11a7ee7ac58`
- Verification revision: `fc46e4f4802a06a3b77516c622b0ff0b8c2f1695`
- Hosted run: https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47584191711

## Scope

This review is limited to the stateless EIP-712 digest primitive. It checks the source's calldata contract, ABI canonicality, struct preimage, domain preimage, final EIP-191 envelope, scratch-memory ranges, and agreement with the independent reference vectors.

It does not audit Huff Neo, establish compiler correctness, prove the EIP-712 schema is the right long-term protocol, review downstream consumers, or establish production readiness.

## Source-level trace

### Dispatch and calldata

- `MAIN` reads the first calldata word, shifts by 224 bits, and dispatches only the `hashCapability` selector.
- Unknown selectors revert.
- `HASH_CAPABILITY` requires exactly `0x124` bytes: four selector bytes plus nine ABI words.
- The nine words are copied from calldata offset `0x04` into scratch memory `0x00..0x11f`.
- Short and trailing calldata are rejected by the exact-size check.

### Canonicality and interval

- Address words at `0x00` and `0x20` must have their upper 96 bits clear.
- uint48 words at `0xc0` and `0xe0` must have their upper 208 bits clear.
- The interval check rejects `validAfter > expiry`.
- Equality is structurally accepted. This function does not compare either value with `TIMESTAMP`; temporal authorization belongs to a consumer/state machine.
- The full uint256 nonce is retained without narrowing.

### Struct hash

The ten-word preimage is written at `0x120..0x25f`:

1. Capability type hash
2. issuer
3. subject
4. applicationDomain
5. operationHash
6. dataCommitment
7. policyCommitment
8. validAfter
9. expiry
10. nonce

The contract hashes exactly `0x140` bytes beginning at `0x120`, then stores the struct hash at `0x120`.

### Domain separator and final digest

- The five-word EIP-712 domain preimage occupies `0x00..0x9f`: domain type hash, name hash, version hash, runtime `CHAINID`, and runtime `ADDRESS`.
- Its hash is retained at `0x140`.
- The final preimage is exactly 66 bytes: `0x1901 || domainSeparator || structHash`.
- The unaligned writes at offsets `0x00`, `0x02`, and `0x22` form the intended contiguous byte string; the contract hashes exactly `0x42` bytes.
- The result is returned as one 32-byte word.

### Memory-range review

The initial calldata copy occupies `0x00..0x11f`. The struct preimage is at `0x120..0x25f`. The domain preimage later reuses `0x00..0x9f` after the struct hash has been computed. The final 66-byte digest preimage reuses the low memory region after the domain separator has been computed. No Solidity free-memory pointer or persistent storage is used. This is a scratch-memory contract, not Solidity-managed memory.

## Invariants and current evidence

| Property | Evidence | Result |
|---|---|---|
| Exact selector dispatch | Native unknown-selector test | Pass |
| Exact calldata size | Short and trailing calldata tests | Pass |
| Canonical address words | High-bit mutation tests | Pass |
| Canonical uint48 words | High-bit mutation tests | Pass |
| Ordered validity interval | Reversed and equal-boundary tests | Pass |
| All nine fields affect the digest | Nine one-field mutations and independent ethers reference | Pass |
| Chain separation | Chain-ID mutation vector | Pass |
| Verifying-contract separation | Alternate target-address test | Pass |
| Maximum canonical field widths | Maximum-address/bytes32/uint48/uint256 vector | Pass |
| EIP-712 typed-data agreement | Independent ethers 6.17.0 vectors | Pass |

Hosted run 47584191711 passed:
- Huff Neo 1.7.1 baseline and relaxed-jump compilation, Cancun target.
- 21/21 native base tests in baseline mode.
- 1/1 alternate verifying-contract test in baseline mode.
- 21/21 native base tests in relaxed-jump mode.
- 1/1 alternate verifying-contract test in relaxed-jump mode.
- 20/20 independent ethers 6.17.0 reference assertions.

The maximum-width vector is:
- addresses: maximum canonical 160-bit values;
- all four bytes32 fields: all bits set;
- `validAfter = expiry = 2^48 - 1`;
- `nonce = 2^256 - 1`;
- digest: `0xcdd0f3d4ac4c4e86315323ec862ab1e2dd04c48ab9f58290d1f8a2076de7a150`.

The Huff runner reported 4,487 gas for that test case. Native test-runner gas is not a deployment benchmark.

## Deliberate boundaries (not bugs in this primitive)

- No signature validation or signer recovery.
- No issuer registry or trust decision.
- No nonce ownership, consumption, or replay protection.
- No current-time validity check.
- No delegation or revocation.
- No validation that applicationDomain is the consumer's expected value.
- No interpretation or canonical derivation of operationHash, dataCommitment, or policyCommitment.
- No proof that a subject or evaluator performed or obeyed the named operation.
- No output-disclosure enforcement.

The caller/consumer must not mistake a well-formed digest for an authorized capability.

## Review observations / follow-up

1. The primitive currently uses empty revert data for every rejection. This is compact and fail-closed, but downstream diagnostics cannot distinguish malformed selector, length, canonicality, or interval failures. If richer errors are desired, specify them as a deliberate ABI change and test exact revert payloads.
2. Zero issuer/subject addresses and zero opaque commitments are not rejected. That is consistent with a pure typed-data hashing primitive; a stateful consumer must impose any required semantic non-zero rules.
3. Equality of validity endpoints is accepted. A consuming state machine must choose inclusive/half-open temporal semantics and test the exact boundary at `block.timestamp`.
4. The current EIP-712 domain binds chain ID and verifying-contract address, while fork-aware chain trust identity must be included in the consumer-pinned `applicationDomain`. The primitive cannot authenticate that derivation.
5. The commitment preimage proposal and ADR-0006 remain unaccepted. Do not implement downstream signature/state machines until application/operation/data/policy preimages and time/nonce semantics are frozen.

## Conclusion

No source-level defect was identified in the reviewed calldata-to-EIP-712 hashing path, and the current implementation matches its independent typed-data vectors, including the maximum-width boundary case. This is an internal review conclusion only, not an independent audit or production security claim.
