# Huff Neo Binary Pin

**Compiler:** Huff Neo hnc 1.7.1  
**Release tag:** v1.7.1  
**Source commit:** 2fe1d0c99a6cebd085342ad90415ab09bb71bf7a  
**Release page:** https://github.com/cakevm/huff-neo/releases/tag/v1.7.1

## Apple Silicon binary

- Asset: hnc-v1.7.1-aarch64-apple-darwin.tar.gz
- Release asset ID: 672958505
- Size: 17,956,518 bytes
- SHA-256: 8928ff494b1c78955cd6d233d1bd3762f83375584a8536cc9fe14edb61c4628b
- Download: https://github.com/cakevm/huff-neo/releases/download/v1.7.1/hnc-v1.7.1-aarch64-apple-darwin.tar.gz

## Linux x86_64 validation binary

- Asset: hnc-v1.7.1-x86_64-unknown-linux-gnu.tar.gz
- Release asset ID: 672947687
- Size: 19,528,589 bytes
- SHA-256: da57ff18630d75a27499adea7fe8e31a1cdb7984842b5ec533a32b3bdae1f1e2
- Download: https://github.com/cakevm/huff-neo/releases/download/v1.7.1/hnc-v1.7.1-x86_64-unknown-linux-gnu.tar.gz

The hashes above are the SHA-256 digests reported by the GitHub release asset metadata. They have not yet been independently recomputed from downloaded bytes in this environment.

## Operational policy

- Prefer the official architecture-matched release artifact over building the Rust workspace on a constrained machine.
- Verify the downloaded file with SHA-256 before extraction or execution.
- Verify the compiler version output after extraction.
- Keep the binary outside source control; commit this manifest, not a platform-specific executable.
- Preserve the exact artifact and provenance in the build cache/CI artifact store when implementation begins.
- Do not execute the moving hnc-up installer as a substitute for verifying the pinned artifact.

## Status

The official Linux x86-64 release binary was downloaded and executed by the pinned hosted toolchain action; `hnc 1.7.1 (rev: 2fe1d0c9)` was observed. CapabilityDigest compiled and its native tests passed on the hosted Linux runner. The release asset's published SHA-256 metadata was not independently recomputed from the downloaded bytes. The Apple Silicon asset has not yet been downloaded, checksum-verified, or executed. See `docs/research/HUFF-NEO-SANDBOX-EXECUTION-RECORD-0001.md` for run IDs and artifact hashes.
