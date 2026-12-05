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
