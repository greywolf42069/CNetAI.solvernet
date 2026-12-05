# SolverNet Go MPT prototype

This module exposes an explicit MappingClaim input model and a narrow policy adapter around **go-ethereum v1.17.11**. It reuses Geth for Ethereum trie traversal, RLP decoding, and legacy Keccak. It does not fork or reimplement the MPT algorithm.

## Owned boundary

- Strict JSON decoding: bounded input, duplicate-key rejection, unknown-field rejection, object-root requirement, and trailing-value rejection
- Canonical lowercase hex and unsigned-decimal parsing
- Proof-node count/size bounds, duplicate rejection, immutable copies, and exact node-consumption checks
- Missing-node versus malformed-proof classification
- Account-first verification of the token contract's state-trie account before trusting its authenticated storage root
- Mandatory comparison of the authenticated token code hash against a caller-pinned expected hash
- Correct separation of keccak256(tokenAddress[20]) from keccak256(abi.encode(userAccount, mappingBaseSlot))
- Explicit StateExclusionOnly; absence is never silently promoted to a zero-balance claim
- Typed policy outcomes and adversarial/fuzz tests

## Prototype bounds

Current limits are intentionally provisional:
- 256 proof nodes
- 4 KiB per node
- 512 KiB combined proof bytes
- 4 MiB JSON input

These must be measured against real proof distributions and hostile-input tests before use in a production API.

## Verification

From this module directory:

~~~sh
go test -race -count=1 ./...
go test -run=^$ -fuzz=FuzzVerifyProofNoPanic -fuzztime=30s .
go build ./cmd/mpt-smoke
~~~

CI pins Go 1.27.4 (the supported build toolchain) and Geth v1.17.11; go.mod retains a 1.25.0 minimum for Geth compatibility. CI runs race tests, go vet, strict fixture and JSON Schema validation, a short fuzz smoke, go-licenses inventory, govulncheck in source and built-binary modes, and a separate Node 26.14.0 EthereumJS MPT differential oracle. The JavaScript oracle is test-only and is not a production dependency.

## Explicit non-claims

This prototype does not authenticate execution headers or finality, maintain a trusted token code-hash/storage-layout registry, bind a claim to a production ChainTrustProfile/capability, or provide operator privacy. Ordinary MPT verification exposes the authenticated storage value to the verifier. A production privacy-preserving design must keep the balance and proof witness inside an appropriate ZK relation or select and document a different trusted-computation model.

No real-chain fixture, independent Alloy differential run, final license decision, independent security review, or privacy-preserving state proof has been completed. The current source and binary vulnerability scans reported no known findings for the pinned build; rerun them after every dependency/toolchain change.
