# Huff Neo sandbox and hosted-runner execution record

**Date:** 2026-12-05  
**Compiler pin:** Huff Neo 1.7.1  
**Release commit:** 2fe1d0c99a6cebd085342ad90415ab09bb71bf7a

## Local execution attempt in the ChatGPT sandbox

Environment inspection returned:
- OS/kernel: Linux x86-64
- Architecture: x86_64
- Node.js: v22.16.0
- npm: available
- curl, tar, sha256sum: available
- cargo, forge, hnc: not present on PATH
- filesystem: 32 GB overlay, approximately 30 GB free at inspection

Attempted to fetch the official Linux x86-64 release asset directly from GitHub. The sandbox could not resolve github.com (curl exit status 6, DNS resolution failure). The download did not begin; no archive bytes were obtained, no checksum was computed, and no compiler process ran.

The ChatGPT sandbox therefore cannot currently perform this network-dependent installation. This is an environment network boundary, not an architecture or compiler incompatibility.

## Hosted runner fallback

Added .github/workflows/huff-toolchain.yml to use a hosted Ubuntu 24.04 runner. It pins the official cakevm/huff-neo-toolchain action to commit 65b08ca4fdef76e097484d376b4621ae8cc77b21 and requests compiler version 1.7.1 for unknown-linux-gnu. It captures the runner identity, compiler version, and CLI help as an artifact.

The workflow file commit is 27c1ae698b4345b49b3f18a4500f28bc0dbf5970.

A query for workflow runs associated with that push commit returned zero runs. The available GitHub connection exposes repository file writes and workflow-run reads, but no workflow-dispatch action. Thus this environment has not yet obtained a hosted-runner execution. Do not represent the compiler as installed or tested.

## Known release digest

The GitHub release metadata reports the Linux x86-64 artifact digest as:

```
da57ff18630d75a27499adea7fe8e31a1cdb7984842b5ec533a32b3bdae1f1e2
```

This is release metadata, not an independently recomputed digest.

## Evidence classification

| Claim | State |
|---|---|
| Official Huff Neo release and Linux asset identified | Verified from GitHub release metadata |
| Release SHA-256 metadata recorded | Verified as metadata |
| ChatGPT sandbox architecture identified | Observed |
| Direct sandbox download | Failed before transfer: DNS resolution |
| Compiler installation | Not performed |
| Binary checksum recomputation | Not performed |
| Compiler invocation | Not performed |
| Huff fixture compilation | Not performed |
| Native Huff tests | Not performed |
| Hosted GitHub Actions run | No run observed for bootstrap commit |

No production source, build output, or passing test is implied by this record.


## Subsequent hosted-runner execution (2026-12-05)

The original local sandbox result above remains accurate: direct download failed before transfer because the sandbox could not resolve GitHub. The hosted-runner fallback has since executed successfully; the earlier statement that no hosted run was observed applies only to the initial bootstrap commit.

- Workflow: `.github/workflows/huff-toolchain.yml`
- Pinned toolchain action: `cakevm/huff-neo-toolchain@65b08ca4fdef76e097484d376b4621ae8cc77b21`
- Compiler output: `hnc 1.7.1 (rev: 2fe1d0c9)`
- Final CI run: [47551983395](https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47551983395)
- Tested source/test/workflow commit: `12b5ee92e8dab0c595626b5c8a6037eeb05255b6`
- Build/test EVM baseline: Cancun (a reproducible test baseline only; deployment target remains unselected)
- Creation bytecode: 382 bytes; SHA-256 `574b0443d7cc4da4814e26c68b4d027e687984405cb1ba10a8ddd1936731882a`
- Runtime bytecode: 372 bytes; SHA-256 `afe5c56d01fd24b6f06117e417d49a63fe2ef359c8a456bbdcac86d935e4e8ed`
- Native Huff tests: 19 passed, 0 failed; separate alternate-address domain test: 1 passed, 0 failed.
- Independent EIP-712 reference: ethers 6.17.0, 18 assertions passed using committed `test/reference/package-lock.json` and `npm ci`.
- Artifact: [15946301142](https://github.com/greywolf42069/CNetAI.solvernet/actions/runs/47551983395/artifacts/15946301142), archive SHA-256 `bfe20cac97a80ef5beda3b52e4b63a2aaaeafb17f93aa34fa75083782839a270`.

## Updated evidence classification

| Claim | State |
|---|---|
| Official Huff Neo release and Linux asset identified | Verified from GitHub release metadata |
| Release SHA-256 metadata recorded | Verified as metadata; downloaded binary hash not independently recomputed |
| ChatGPT sandbox architecture identified | Observed |
| Direct sandbox download | Failed before transfer: DNS resolution |
| Hosted Linux hnc 1.7.1 installation/execution | Verified through pinned toolchain action and version output |
| CapabilityDigest compilation | Passed on hosted Linux runner, explicit Cancun baseline |
| Native Huff adversarial tests | 19/19 base suite and 1/1 alternate verifying-contract test passed |
| Independent EIP-712 reference | 18/18 ethers 6.17.0 assertions passed |
| Runtime bytecode/disassembly | 372-byte runtime captured; manual opcode review completed |
| Apple Silicon binary execution/checksum | Not yet verified |
| Foundry integration test | Not yet run |
| Independent contract security audit | Not started |

This record now distinguishes the failed local sandbox download from the successful hosted Linux compiler and test execution. Neither result proves Apple Silicon compatibility or production security.
