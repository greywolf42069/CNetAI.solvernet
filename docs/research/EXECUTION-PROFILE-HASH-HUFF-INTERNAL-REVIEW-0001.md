# ExecutionProfileHash Huff internal review 0001

- Date: 2026-12-06
- Status: Internal source-level review; independent security review not performed
- Reviewed source: `contracts/huff/ExecutionProfileHash.huff`
- Verification revision: `a441d1c73f5eee2cec22aafe10aa1858f4d60486`
- Hosted Huff CI: https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47590787867

## Scope

This review checks selector dispatch, exact calldata length, two-word argument copying, uint8 canonicality, typed preimage ordering/length, output behavior, and agreement with the ethers reference. It does not accept the candidate profile, prove execution semantics, audit Huff Neo, or establish production readiness.

## Source trace

1. `MAIN` accepts only `executionProfileHash(uint8,uint8)`.
2. The function requires exactly `0x44` calldata bytes.
3. Two ABI words are copied from calldata offset `0x04` to memory `0x20..0x5f`.
4. Each word is shifted right by 8 bits and must become zero, enforcing canonical uint8 zero-extension.
5. The type hash is stored at `0x00`; exactly `0x60` bytes are hashed and returned.

## Adversarial finding and correction

The first implementation shifted each uint8 word right by 248 bits. That only inspected the highest byte and did not reject values such as 256. The native non-canonical-input test failed in hosted CI run 47590513366. The implementation was corrected to shift right by 8 bits, which checks every bit above the low byte. A second profile review also required fail-closed rejection of any enum value other than predicate 1 and output mode 1, as those are the only values currently specified by candidate V1. The complete rerun, including the new unsupported-enum cases, passed in 47590787867.

This is a real defect in the first draft, not a waived test. The corrected source is the only version whose success is recorded below.

## Invariants and evidence

| Property | Evidence | Result |
|---|---|---|
| Exact selector | Native unknown-selector test | Pass |
| Exact calldata size | Native short/trailing calldata tests | Pass |
| Canonical uint8 predicate | Native high-bit test | Pass |
| Canonical uint8 output mode | Native high-bit test | Pass |
| Unsupported predicate values rejected | Native zero/unknown enum tests | Pass |
| Unsupported output-mode values rejected | Native zero/unknown enum tests | Pass |
| Type hash and word order | Native synthetic profile vector | Pass |
| Independent implementation agreement | ethers 6.17.0 reference | Pass |
| Both fields affect output | Reference-side mutations | Pass |

Hosted run 47590787867 completed successfully on source revision a441d1c73f5eee2cec22aafe10aa1858f4d60486. Baseline and relaxed-jump compilation and native tests passed. The corrected native suite contains ten tests. The ethers reference checked the type hash, canonical vector, and two independent field mutations.

## Deliberate boundaries

- Enum values are hashed but not semantically validated; the candidate profile currently proposes predicate 1 and output mode 1.
- No execution or disclosure enforcement is provided.
- No storage, logs, external calls, or state transitions exist.
- The candidate profile remains unaccepted.
- No independent security review has been performed.

## Conclusion

The corrected implementation enforces the complete uint8 ABI width and matches the proposed synthetic vector. The failed first draft is preserved as a review finding; only the corrected revision is CI-verified.
