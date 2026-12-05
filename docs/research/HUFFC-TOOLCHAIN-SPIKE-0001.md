# Huff Neo Toolchain Spike 0001

**Status:** Initial candidate compile and native test spike passed on hosted Linux; broader compiler fixture matrix and Apple Silicon validation pending  
**Compiler:** Huff Neo hnc 1.7.1  
**Pinned source commit:** 2fe1d0c99a6cebd085342ad90415ab09bb71bf7a

## Selected ecosystem

Use the maintained Huff Neo family:
- Compiler and native test runner: https://github.com/cakevm/huff-neo
- Foundry integration: https://github.com/cakevm/foundry-huff-neo
- Project template: https://github.com/cakevm/huff-neo-project-template
- Example/library ecosystem: https://github.com/cakevm/huffmate-neo

The compiler binary is named hnc, not huffc. It is documented as a drop-in replacement for huffc. The legacy TypeScript huffc and huff-rs are archived; do not install either for this project.

## Pinning

Use release 1.7.1 at commit 2fe1d0c99a6cebd085342ad90415ab09bb71bf7a. Do not install from an unpinned main or nightly channel.

Upstream's release workflow publishes architecture-specific binaries, including aarch64-apple-darwin. Prefer that binary for Apple Silicon rather than compiling the entire Rust workspace on the user's 16 GB M1 machine. Verify the downloaded artifact checksum against the release metadata and preserve version output, source commit and release tag, target triple, artifact filename and SHA-256, and installation provenance.

The upstream installer modifies shell startup configuration and downloads a moving installer script. Do not run it blindly. Fetch the pinned release artifact directly and verify it before execution.

## First validation sequence

1. Verify binary identity and architecture.
2. Compile the minimal Hello World fixture.
3. Run a Huff-native test asserting exact returned bytes.
4. Inspect initcode and runtime bytecode separately.
5. Record bytecode hashes and explicit EVM target.
6. Run the same semantic fixture through Foundry integration as a cross-check.
7. Add one adversarial fixture per compiler behavior before writing production code.

The existing Hello World fixture is a minimal compile smoke test only. It is not a security test and is not production code.

## EVM target

Never rely on the compiler's default EVM target. Set the target explicitly in each build/test invocation and in project configuration. The compiler's supported opcode set may exceed the opcode set active on SolverNet's eventual deployment chain.

## Fixture expansion

After Hello World, add fixtures for macro composition and argument substitution; compile-time loop/conditional behavior where used; label scoping and forward references; constructor/runtime boundaries; calldata length and selector checks; exact revert payloads; external-call failure handling; storage invariants; and bytecode reproducibility.

For each fixture, define semantic expectations before compiling. Capture source, compiler command, output, disassembly, bytecode hash, EVM revision, and test result.

## Current evidence state

Huff Neo 1.7.1 has been installed and executed on a hosted Ubuntu 24.04 x86-64 runner through the pinned toolchain action. `contracts/huff/CapabilityDigest.huff` compiled for an explicit Cancun baseline; 19 native Huff tests and a separate verifying-contract domain test passed. An ethers 6.17.0 reference script passed 18 assertions using a committed npm lockfile. Creation/runtime bytecode and hashes are recorded in the contract journal and `docs/research/HUFF-NEO-SANDBOX-EXECUTION-RECORD-0001.md`.

Still pending: Apple Silicon artifact verification, the broader compiler fixture matrix, Foundry integration, and independent contract security review. The local ChatGPT sandbox still cannot download the release asset directly because outbound DNS resolution fails.
