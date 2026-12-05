# MPT Go dependency license review 0001

- Date: 2026-12-05
- Status: Preliminary path-level review; not legal advice
- Prototype: prototypes/mpt-go
- Geth: v1.17.11
- Scanner: google/go-licenses v2.0.1
- Build toolchain: Go 1.27.4
- Module path: github.com/greywolf42069/CNetAI.solvernet/prototypes/mpt-go
- Evidence run: https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47578688477
- Artifact: https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47577923061/artifacts/15956652529

## Summary

The first dependency-license scan found no unknown third-party dependency license in the imported package report, but it exposed two items that require explicit treatment:

1. The scanner attributes GPL-3.0 to the go-ethereum module root because it selects the repository's COPYING file. Geth's own README states that library code outside the cmd directory is LGPL-3.0. The exact imported source files in trie, common, crypto, rlp, and ethdb carry LGPL-3.0 headers. This is a path-level classification discrepancy, not a reason to ignore the scanner output.
2. The SolverNet prototype module itself is reported as Unknown because this repository has not yet assigned a LICENSE file. Public visibility is not a license grant. Decide the repository license before external redistribution.

Do not mark the license gate complete until the report is reviewed against the exact imported package paths, the full notices are preserved, and the repository's own license is decided.

## Geth path-level evidence

The imported Geth source paths reviewed at v1.17.11 include:
- trie/proof.go
- trie/trie.go
- common/types.go
- crypto/crypto.go
- rlp/decode.go
- ethdb/database.go

Each of those source headers identifies the go-ethereum library and grants it under GNU LGPL v3.0 or later.

Geth's README makes the boundary explicit:
- all code outside cmd is licensed under GNU LGPL v3.0;
- code inside cmd (the executable binaries) is licensed under GNU GPL v3.0.

The license scanner's module-root row points to COPYING and labels the module root GPL-3.0. The upstream repository also contains COPYING.LESSER. Keep both source documents and the package-path distinction in the compliance record. Do not copy or modify Geth source in this prototype.

Geth also has package-specific licenses surfaced by the scanner:
- crypto/keccak: BSD-3-Clause
- crypto/secp256k1: BSD-3-Clause
- metrics: BSD-2-Clause

A statically linked Go executable includes the Geth library code. Review the LGPL v3 combined-work and relinking/source obligations before distributing binaries; obtain legal review rather than assuming static linking is automatically compliant.

## Other imported dependency licenses

The scanner report identifies these licenses:

| Dependency | License |
|---|---|
| github.com/bits-and-blooms/bitset v1.20.0 | BSD-3-Clause |
| github.com/consensys/gnark-crypto v0.18.1 | Apache-2.0 |
| github.com/crate-crypto/go-eth-kzg v1.5.0 | Apache-2.0 |
| github.com/emicklei/dot v1.6.2 | MIT |
| github.com/ferranbt/fastssz v0.1.4 | MIT |
| github.com/gofrs/flock v0.12.1 | BSD-3-Clause |
| github.com/golang/snappy | BSD-3-Clause |
| github.com/holiman/uint256 v1.3.2 | BSD-3-Clause |
| github.com/klauspost/cpuid/v2 v2.3.0 | MIT |
| github.com/minio/sha256-simd v1.0.0 | Apache-2.0 |
| github.com/mitchellh/mapstructure v1.4.1 | MIT |
| golang.org/x/sync v0.22.0 | BSD-3-Clause |
| golang.org/x/sys v0.47.0 | BSD-3-Clause |
| gopkg.in/yaml.v2 v2.4.0 | Apache-2.0 |

This is the scanner's imported-package report, not a complete inventory of every module in Geth's 179-module module graph. Preserve the generated CSV artifact and rerun after dependency changes.

## Required follow-up

- Decide and add the SolverNet repository license.
- Review the go-ethereum root GPL scanner classification against the LGPL headers and upstream README; retain the discrepancy in the notices rather than silently rewriting scanner output.
- Include applicable third-party notices and license texts for redistributed source/binaries.
- Re-run the report on the supported Go toolchain and after any Geth/dependency upgrade.
- Complete the vulnerability scan separately; a clean symbol-reachability result does not mean every required module has zero advisories.

## Vulnerability scan evidence

The same Go 1.27.4 hosted run executed govulncheck v1.10.0 in both source mode and built-binary mode. Both reports state: **No vulnerabilities found.** The scan covers the current imported package graph and the built smoke binary at that commit; it is point-in-time evidence, not proof that the entire 179-module Geth module graph has no advisories or that the code is secure. Re-run after every dependency/toolchain update.

