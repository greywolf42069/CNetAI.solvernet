# Go MPT adapter hardening review 0001

- Date: 2026-12-05
- Status: Internal adversarial review pass; independent security review outstanding
- Source commit: cdc78bcc2fbb60ce14ec22bd775f93fed9b7f053
- Hosted verification: https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47581128076

## Findings and changes

| Finding | Risk | Change |
|---|---|---|
| Empty trie root was an exported mutable package variable | A caller could reassign the sentinel and alter the empty-proof acceptance branch | Replaced it with an unexported package variable |
| Empty-root branch checked only root plus empty proof, but other proof shapes could fall through to Geth | Noncanonical or irrelevant nodes might be accepted by upstream behavior | Canonical empty root now accepts only an empty proof; any supplied node returns the unused-node category |
| Claim adapter wrapped inner proof errors with `%v` | Callers lost the missing-node/malformed/expectation error category | Multi-`%w` wrapping preserves both the claim-level and proof-level sentinel |
| Caller-owned expected-balance pointer was read repeatedly | A mutable alias could change the expected value during a call | Snapshot the expected integer at function entry |
| Strict JSON scanner had no explicit nesting bound | Deeply nested untrusted JSON could consume excessive stack/CPU | Added a 64-container nesting limit |
| Go JSON decoding can replace invalid UTF-8 | Malformed byte sequences could be normalized rather than rejected | Reject invalid UTF-8 before token scanning |
| Token-contract address and mapping-owner address are distinct protocol roles | A role mix-up can authenticate the wrong account or storage slot | Added negative tests for wrong token address and wrong mapping owner |
| Absence and zero are not interchangeable | An included storage value must not satisfy an exclusion-only claim; a missing slot is not itself a public zero-balance statement | Added explicit included-value rejection for exclusion claims and inclusion/exclusion expectation tests |

## Hosted evidence

- 38/38 Go unit tests pass with the race detector.
- `go vet` passes.
- Both synthetic fixtures pass strict decoding, schema validation, and end-to-end verification.
- EthereumJS MPT v10.1.3 independently checks the synthetic fixtures, non-empty exclusion, hashed branch, and embedded extension vectors.
- Go and EthereumJS independently encode hashed-branch and embedded-extension nodes and assert identical Keccak roots.
- Proof-adapter fuzz smoke: 219,904 executions in approximately 6 seconds; 3 newly interesting inputs.
- Source and built-binary govulncheck scans report no known vulnerabilities; npm audit reports zero vulnerabilities for the test-only oracle dependency tree.

## Remaining boundaries

This review covers the Go adapter and its current synthetic test corpus. It is not an independent audit and does not establish production readiness.

Still unresolved:
- State root must be authenticated against a trusted chain header/finality profile; the adapter accepts a caller-supplied root.
- Expected token code hash and mapping base slot must come from a reviewed, trusted registry; that registry is not implemented.
- The supported token model remains reviewed non-proxy conventional ERC-20 mappings only.
- Proof and JSON bounds are provisional pending real-chain proof distributions.
- The EthereumJS differential corpus is still synthetic; no authenticated real-chain fixture is committed.
- No ZK state-provenance proof or operator-privacy guarantee exists.
- Repository-level license remains unresolved; the public repository currently has no LICENSE file.
- Independent security review remains required before production claims or live use.
