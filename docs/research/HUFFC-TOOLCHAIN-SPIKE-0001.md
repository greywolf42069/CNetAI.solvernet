# Huffc Toolchain Spike 0001

**Status:** Prepared; local execution pending  
**Date:** 2026-12-05  
**Compiler decision:** ADR-0004 selects `huffc@0.0.25`  
**Scope:** Validate package installation, runtime compatibility, and the first compiler output. No production contract work.

## Why this spike is intentionally small

The original `huffc` package is archived and declares broad semver ranges for its runtime dependencies. Its package manifest lists `@ethersproject/abi`, `bn.js`, `commander`, `ganache`, `ts-node`, and `typescript`; Ganache also brings platform-sensitive transitive dependencies. The upstream repository's Yarn lock is useful provenance, but it is not a lockfile for this isolated consumer workspace. We must generate and retain a consumer lockfile rather than copying an unrelated lockfile and calling it reproducible.

The first fixture is the minimal Hello World program documented by the upstream project. It exercises parsing, macro entrypoint handling, constructor/runtime assembly, and bytecode emission without introducing application semantics.

## 1. Pin and lock the compiler

The isolated workspace is `toolchain/huffc/`.

- `package.json` pins `huffc` to the exact version `0.0.25`.
- Generate `package-lock.json` using the Node/npm versions recorded in the run log.
- Commit the lockfile, including registry resolution URLs and integrity values.
- Preserve the exact npm tarball and its SHA-512 integrity from the registry metadata or lockfile.
- Use `npm ci` for subsequent clean installs; do not use a floating global install.

Initial commands, from the repository root:

```sh
cd toolchain/huffc
node --version
npm --version
npm install --package-lock-only --ignore-scripts
npm ci
npm ls huffc --depth=0
./node_modules/.bin/huffc --version
```

Expected compiler version: `0.0.25`. If the version output differs, stop.

Do not run install scripts with elevated privileges. Do not use `sudo npm`. Preserve the generated lockfile and installation logs.

## 2. Verify Apple Silicon compatibility

Record these outputs before changing the machine:

```sh
uname -m
node -p 'JSON.stringify({platform:process.platform, arch:process.arch, node:process.version})'
npm config get arch
npm config get platform
```

For native Apple Silicon execution, `uname -m` and Node's `process.arch` should both report `arm64`. If the shell is arm64 but Node reports `x64`, Node is running under Rosetta or an x64 installation is first on PATH.

Then run the compiler version and fixture commands below. Installation success alone is not proof that the compiler executes correctly. Record any optional-dependency warnings and any native module that loads from an x64 binary.

No Node version is selected by this document. Choose a currently supported Node LTS release compatible with the package, record its exact version, and test it. The package's old `engines` lower bound is not a compatibility guarantee for modern Node.

## 3. Compile the first fixture

From `toolchain/huffc/`:

```sh
npm run huffc:version
npm run compile:hello
```

The fixture's runtime behavior must return exactly:

```
0x48656c6c6f2c20776f726c6421
```

The compiler's emitted creation bytecode must be captured verbatim. Do not assume the sample bytecode in old documentation is byte-for-byte stable across dependency or compiler environments.

## Evidence required before calling the spike green

Record in a committed run report:

- repository commit SHA and dirty/clean state;
- macOS version and hardware architecture;
- Node and npm versions, plus whether Node is native arm64 or translated x64;
- exact `huffc` version;
- package-lock SHA-256 and compiler tarball SHA-512 integrity;
- clean-install result from `npm ci`;
- full compiler command and exit status;
- exact creation bytecode and its Keccak-256 hash;
- independently disassembled initcode and runtime bytecode;
- execution result from an EVM implementation independent of the compiler;
- warnings, failures, and deviations.

A compile that merely exits zero is not enough. We need to independently establish the returned bytes and separate initcode from deployed runtime code.

## Next fixture gates (after Hello World)

Only after the first fixture works, add one fixture at a time for:

1. nested macro invocation and argument substitution;
2. constants and compile-time expressions;
3. label scoping, forward references, and duplicate-label rejection;
4. constructor/runtime separation;
5. calldata bounds and selector dispatch;
6. exact custom revert payloads;
7. external-call success and failure paths;
8. unsupported opcode / target-chain compatibility behavior.

Each fixture gets expected semantics before compiler output is reviewed. Do not add gas microbenchmarks until the fixture corpus is semantically stable.

## Current result

No package installation, lockfile generation, Apple Silicon execution, compilation, EVM execution, or bytecode inspection is claimed yet. This document and the fixture are preparation, not test evidence.
